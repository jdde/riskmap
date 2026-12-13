package input

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jdde/riskmap/internal/config"
)

// This file finds rule files and lists file trees: the rule file in the root
// together with the partial configs below it (section 9 of SPEC.md), and the
// files that the checks of "riskmap validate" run against (section 4).

// RuleFilesInDir reads the rule file in dir and every partial config below it.
// The result maps each path, relative to dir and written with "/", to the
// content of the file. It is nil if dir holds no rule file in its root.
//
// The partial configs are the ones WorkingTree would list: in a git work tree
// the files git tracks plus new files that are not ignored.
func RuleFilesInDir(dir string) (map[string][]byte, error) {
	if _, err := os.Lstat(filepath.Join(dir, config.FileName)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var paths [][]byte
	var err error
	if inWorkTree(dir) {
		// The pathspec lets git do the filtering; "**/" also matches the root.
		paths, err = Git{Dir: dir}.listFiles("--", ":(glob)**/"+config.FileName)
	} else {
		paths, err = walk(dir)
	}
	if err != nil {
		return nil, err
	}
	return ReadRuleFiles(dir, paths)
}

// ReadRuleFiles reads the rule file in dir and the partial configs among
// paths, a listing of the files below dir such as WorkingTree returns. The
// result is as for RuleFilesInDir.
func ReadRuleFiles(dir string, paths [][]byte) (map[string][]byte, error) {
	root, err := os.ReadFile(filepath.Join(dir, config.FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{config.FileName: root}
	for _, path := range paths {
		name := string(path)
		if name == config.FileName || !config.IsRuleFile(path) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if errors.Is(err, fs.ErrNotExist) {
			// Tracked, but deleted in the working directory.
			continue
		}
		if err != nil {
			return nil, err
		}
		files[name] = data
	}
	return files, nil
}

// RuleFiles reads the rule file in Dir and every partial config below it as
// they were in a commit. The result is nil if the commit has no rule file in
// Dir.
func (g Git) RuleFiles(commit string) (map[string][]byte, error) {
	paths, err := g.Tree(commit)
	if err != nil {
		return nil, err
	}
	var names []string
	hasRoot := false
	for _, path := range paths {
		if config.IsRuleFile(path) {
			names = append(names, string(path))
			hasRoot = hasRoot || string(path) == config.FileName
		}
	}
	if !hasRoot {
		return nil, nil
	}
	files := map[string][]byte{}
	for _, name := range names {
		data, err := g.ReadFile(commit, name)
		if err != nil {
			return nil, err
		}
		files[name] = data
	}
	return files, nil
}

// Tree lists the files below Dir as they were in a commit, relative to Dir.
func (g Git) Tree(commit string) ([][]byte, error) {
	// Run in Dir, ls-tree only lists what is below it, relative to it.
	out, err := g.run("ls-tree", "-r", "-z", "--name-only", "--end-of-options", commit)
	if err != nil {
		return nil, err
	}
	return SplitNUL(out), nil
}

// WorkingTree lists the files below dir, relative to it and written with "/".
// In a git work tree these are the files git tracks plus new files that are
// not ignored, which is what a change can contain. Elsewhere it is every file
// on disk except those in a ".git" directory.
func WorkingTree(dir string) ([][]byte, error) {
	if inWorkTree(dir) {
		return Git{Dir: dir}.listFiles()
	}
	return walk(dir)
}

// listFiles runs "git ls-files" for the files git tracks and the new ones it
// does not ignore. extra is passed on, for example a pathspec.
func (g Git) listFiles(extra ...string) ([][]byte, error) {
	args := append([]string{"ls-files", "-z", "--cached", "--others", "--exclude-standard"}, extra...)
	out, err := g.run(args...)
	if err != nil {
		return nil, err
	}
	// During a merge conflict, a file is listed once per side.
	return uniqueInOrder(SplitNUL(out)), nil
}

// inWorkTree reports whether dir is inside a git work tree. Without git, or
// outside a repository, it is false.
func inWorkTree(dir string) bool {
	out, err := Git{Dir: dir}.run("rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// walk lists every file below dir, skipping ".git" directories.
func walk(dir string) ([][]byte, error) {
	var paths [][]byte
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		// Rel cannot fail here: WalkDir only hands over paths below dir.
		relative, _ := filepath.Rel(dir, path)
		paths = append(paths, []byte(filepath.ToSlash(relative)))
		return nil
	})
	return paths, err
}

// uniqueInOrder drops repeated paths and keeps the first of each.
func uniqueInOrder(paths [][]byte) [][]byte {
	seen := map[string]bool{}
	out := paths[:0]
	for _, path := range paths {
		if !seen[string(path)] {
			seen[string(path)] = true
			out = append(out, path)
		}
	}
	return out
}
