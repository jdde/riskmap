package input

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

// names returns the keys of a set of rule files in sorted order.
func names(files map[string][]byte) []string {
	out := []string{}
	for name := range files {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func TestRuleFilesInGitWorkTree(t *testing.T) {
	r := newRepo(t)
	r.write(".riskmap.yml", "root\n")
	r.write("apps/api/.riskmap.yml", "api\n")
	r.write("gone/.riskmap.yml", "deleted in the working directory\n")
	r.write(".gitignore", "ignored/\n")
	r.commit("rules")
	r.write("new/.riskmap.yml", "not committed yet\n")
	r.write("ignored/.riskmap.yml", "ignored by git\n")
	if err := os.Remove(filepath.Join(r.dir, "gone", ".riskmap.yml")); err != nil {
		t.Fatal(err)
	}

	files, err := RuleFilesInDir(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(files), []string{".riskmap.yml", "apps/api/.riskmap.yml", "new/.riskmap.yml"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if string(files["apps/api/.riskmap.yml"]) != "api\n" {
		t.Errorf("content: %q", files["apps/api/.riskmap.yml"])
	}

	// From a subdirectory, the paths are relative to it.
	sub, err := RuleFilesInDir(filepath.Join(r.dir, "apps"))
	if err != nil || sub != nil {
		t.Errorf("apps has no rule file of its own: %q, %v", names(sub), err)
	}
	sub, err = RuleFilesInDir(filepath.Join(r.dir, "apps", "api"))
	if got := names(sub); err != nil || !reflect.DeepEqual(got, []string{".riskmap.yml"}) {
		t.Errorf("apps/api: %q, %v", got, err)
	}
}

func TestRuleFilesWithoutGit(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		".riskmap.yml":        "root\n",
		"x/y/.riskmap.yml":    "partial\n",
		".git/.riskmap.yml":   "inside .git, skipped\n",
		"x/y/other.riskmap.y": "not a rule file\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := RuleFilesInDir(dir)
	if got, want := names(files), []string{".riskmap.yml", "x/y/.riskmap.yml"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}

	// The listing holds every file outside .git, also the one that only
	// looks like a rule file.
	tree, err := WorkingTree(dir)
	if got, want := sorted(tree), []string{".riskmap.yml", "x/y/.riskmap.yml", "x/y/other.riskmap.y"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("WorkingTree: got %q, %v; want %q", got, err, want)
	}

	// No rule file in the root: nothing, even with partial configs below.
	if err := os.Remove(filepath.Join(dir, ".riskmap.yml")); err != nil {
		t.Fatal(err)
	}
	if files, err := RuleFilesInDir(dir); err != nil || files != nil {
		t.Errorf("without a root file: %q, %v", names(files), err)
	}
}

func TestRuleFilesErrors(t *testing.T) {
	// The root file cannot be read: it is a directory.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".riskmap.yml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := RuleFilesInDir(dir); err == nil {
		t.Error("a directory named .riskmap.yml: no error")
	}

	// A directory that does not exist cannot be listed.
	if _, err := WorkingTree(filepath.Join(dir, "missing")); err == nil {
		t.Error("WorkingTree of a missing directory: no error")
	}

	// A partial config that git knows but that cannot be read: on disk it
	// has become a directory.
	r := newRepo(t)
	r.write(".riskmap.yml", "root\n")
	r.write("a/.riskmap.yml", "partial\n")
	r.commit("rules")
	if err := os.Remove(filepath.Join(r.dir, "a", ".riskmap.yml")); err != nil {
		t.Fatal(err)
	}
	r.write("a/.riskmap.yml/inside.txt", "now a directory\n")
	if _, err := RuleFilesInDir(r.dir); err == nil {
		t.Error("a partial config that is a directory: no error")
	}

	// A damaged index: git knows the work tree but cannot list it.
	broken := newRepo(t)
	broken.write(".riskmap.yml", "root\n")
	broken.commit("rules")
	if err := os.WriteFile(filepath.Join(broken.dir, ".git", "index"), []byte("damaged"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := RuleFilesInDir(broken.dir); err == nil {
		t.Error("a damaged index: no error")
	}
}

func TestWorkingTreeInGit(t *testing.T) {
	r := newRepo(t)
	r.write("tracked.txt", "a\n")
	r.write(".gitignore", "*.log\n")
	r.write("conflict.txt", "base\n")
	r.commit("base")
	r.git("checkout", "--quiet", "-b", "other")
	r.write("conflict.txt", "other\n")
	r.commit("other")
	r.git("checkout", "--quiet", "main")
	r.write("conflict.txt", "main\n")
	r.commit("main")
	// The merge stops with a conflict; git lists the file once per side.
	cmd := Git{Dir: r.dir}
	if _, err := cmd.run("-c", "user.name=T", "-c", "user.email=t@example.com", "merge", "other"); err == nil {
		t.Fatal("expected a merge conflict")
	}
	r.write("new.txt", "untracked\n")
	r.write("debug.log", "ignored\n")

	tree, err := WorkingTree(r.dir)
	if got, want := sorted(tree), []string{".gitignore", "conflict.txt", "new.txt", "tracked.txt"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func TestGitRuleFiles(t *testing.T) {
	r := newRepo(t)
	r.write(".riskmap.yml", "root\n")
	r.write("apps/api/.riskmap.yml", "api\n")
	r.write("apps/api/main.go", "package main\n")
	base := r.commit("rules")
	r.write("apps/web/.riskmap.yml", "added later\n")
	r.write(".riskmap.yml", "changed later\n")
	head := r.commit("more rules")

	g := Git{Dir: r.dir}
	files, err := g.RuleFiles(base)
	if got, want := names(files), []string{".riskmap.yml", "apps/api/.riskmap.yml"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	if string(files[".riskmap.yml"]) != "root\n" {
		t.Errorf("the root file was read from the wrong commit: %q", files[".riskmap.yml"])
	}

	// In a subdirectory, the paths are relative to it.
	files, err = Git{Dir: filepath.Join(r.dir, "apps", "api")}.RuleFiles(head)
	if got := names(files); err != nil || !reflect.DeepEqual(got, []string{".riskmap.yml"}) {
		t.Errorf("subdirectory: %q, %v", got, err)
	}

	// Without a root file in the commit: nothing.
	files, err = Git{Dir: filepath.Join(r.dir, "apps")}.RuleFiles(head)
	if err != nil || files != nil {
		t.Errorf("no root file: %q, %v", names(files), err)
	}

	// An unknown commit.
	if _, err := g.RuleFiles("no-such-commit"); err == nil {
		t.Error("unknown commit: no error")
	}

	// A damaged repository: the tree is there, the content of a rule file is
	// not.
	hash := r.git("rev-parse", base+":apps/api/.riskmap.yml")
	object := filepath.Join(r.dir, ".git", "objects", hash[:2], hash[2:])
	if err := os.Chmod(object, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(object); err != nil {
		t.Fatal(err)
	}
	if _, err := g.RuleFiles(base); err == nil {
		t.Error("missing object: no error")
	}
}
