package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const example = "../../tests/examples/nextjs-web"

// invoke runs the exporter in the test process and returns what it printed.
func invoke(args ...string) (code int, stdout, stderr string) {
	var out, err bytes.Buffer
	code = run(args, &out, &err)
	return code, out.String(), err.String()
}

// write creates a directory with the given rule file and returns its path.
func write(t *testing.T, rules string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".riskmap.yml"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestExport(t *testing.T) {
	code, stdout, stderr := invoke("--root", example)
	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	for _, want := range []string{
		"version: 1\nmode: observe\n",
		`paths: ["docs/**", "README.md", "!docs"]` + "\n    verdict: { claude: approves, seats: 1 }",
		`      - "!src/**/*.test.tsx"`,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("%q is missing in:\n%s", want, stdout)
		}
	}
	// The example declares dimensions that cannot be exported.
	if !strings.Contains(stderr, "riskmap-to-claude-approvals: warning: not exported") {
		t.Errorf("warning is missing: %q", stderr)
	}
}

func TestOptions(t *testing.T) {
	code, stdout, stderr := invoke("--root", example, "--enforce", "--code-review",
		"--verdict", "low=comments:1", "--verdict", "high=blocks")
	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	for _, want := range []string{
		"verdict: { claude: comments, seats: 1 }",
		"verdict: { claude: blocks }",
		`advisory: ["claude/code_review"]`,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("%q is missing in:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "mode: observe") {
		t.Error("--enforce left the mode line in")
	}
}

func TestVersionAndHelp(t *testing.T) {
	if code, stdout, _ := invoke("--version"); code != exitOK || stdout != "riskmap-to-claude-approvals dev\n" {
		t.Errorf("--version: exit %d, stdout %q", code, stdout)
	}
	if code, stdout, stderr := invoke("--help"); code != exitOK || stdout != "" || stderr != usage {
		t.Errorf("--help: exit %d, stdout %q", code, stdout)
	}
}

func TestWrongUsage(t *testing.T) {
	cases := map[string][]string{
		"flag provided but not defined": {"--nope"},
		"blocks takes no seats":         {"--verdict", "high=blocks:2"},
		`unexpected argument "extra"`:   {"--root", example, "extra"},
	}
	for want, args := range cases {
		code, stdout, stderr := invoke(args...)
		if code != exitUsage || stdout != "" || !strings.Contains(stderr, want) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
}

func TestRuleFileProblems(t *testing.T) {
	// No rule file.
	code, stdout, stderr := invoke("--root", t.TempDir())
	if code != exitInvalid || stdout != "" || !strings.Contains(stderr, "no .riskmap.yml in") {
		t.Errorf("missing: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// An invalid rule file: the problems are printed with their position.
	code, stdout, stderr = invoke("--root", write(t, "version: 1\ndefault: { risk: hihg }\n"))
	if code != exitInvalid || stdout != "" || !strings.Contains(stderr, ".riskmap.yml:2:") {
		t.Errorf("invalid: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// Something that cannot be read as a file: a directory with that name.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".riskmap.yml"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = invoke("--root", dir)
	if code != exitUsage || stdout != "" || stderr == "" {
		t.Errorf("unreadable: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// writeFiles creates a directory with the given files, keyed by their path
// with "/", and returns its path.
func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const withSettings = `version: 1
default: { risk: high }
rules:
  - id: docs
    match: ["docs/*.md"]
    labels: { risk: low }
    reason: "Docs"
x-claude-approvals:
  verdicts: { low: "comments:1" }
  enforce: true
`

func TestSettingsInRuleFile(t *testing.T) {
	dir := write(t, withSettings)
	code, stdout, stderr := invoke("--root", dir)
	if code != exitOK || strings.Contains(stdout, "mode: observe") || !strings.Contains(stdout, "verdict: { claude: comments, seats: 1 }") {
		t.Errorf("settings: exit %d, stderr %q, stdout:\n%s", code, stderr, stdout)
	}

	// Options on the command line win.
	code, stdout, _ = invoke("--root", dir, "--enforce=false", "--verdict", "low=approves:1")
	if code != exitOK || !strings.Contains(stdout, "mode: observe") || !strings.Contains(stdout, "verdict: { claude: approves, seats: 1 }") {
		t.Errorf("options: exit %d, stdout:\n%s", code, stdout)
	}

	// Settings that cannot be read make the rule file unusable here.
	code, stdout, stderr = invoke("--root", write(t, "version: 1\ndefault: { risk: high }\nrules: []\nx-claude-approvals: { enforce: maybe }\n"))
	if code != exitInvalid || stdout != "" || !strings.Contains(stderr, ".riskmap.yml:4:") {
		t.Errorf("bad settings: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestPartialConfigs(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		".riskmap.yml": "version: 1\ndefault: { risk: high }\nrules: []\n",
		"apps/web/.riskmap.yml": `version: 1
rules:
  - id: styles
    match: ["**/*.css"]
    labels: { risk: low }
    reason: "Styles"
`,
	})
	code, stdout, stderr := invoke("--root", dir)
	if code != exitOK || !strings.Contains(stdout, `paths: ["apps/web/**/*.css"]`) || !strings.Contains(stdout, `riskmap rule \"styles\" in apps/web/.riskmap.yml`) {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, stderr, stdout)
	}

	// A partial config that is invalid makes the whole set invalid.
	bad := writeFiles(t, map[string]string{
		".riskmap.yml":   "version: 1\ndefault: { risk: high }\nrules: []\n",
		"a/.riskmap.yml": "version: 1\ndefault: { risk: low }\nrules: []\n",
	})
	code, stdout, stderr = invoke("--root", bad)
	if code != exitInvalid || stdout != "" || !strings.Contains(stderr, "a/.riskmap.yml:2:1:") {
		t.Errorf("invalid partial: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// A directory whose name cannot be written as a pattern. Windows allows
	// no "*" in a file name; TestPattern in
	// internal/export/claudeapprovals covers the translation everywhere.
	if runtime.GOOS != "windows" {
		star := writeFiles(t, map[string]string{
			".riskmap.yml":     "version: 1\ndefault: { risk: high }\nrules: []\n",
			"a*b/.riskmap.yml": "version: 1\nrules: [{ match: [x], labels: { risk: low }, reason: X }]\n",
		})
		code, stdout, stderr = invoke("--root", star)
		if code != exitInvalid || stdout != "" || !strings.Contains(stderr, `the directory "a*b"`) {
			t.Errorf("star: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	}
}

func TestCheck(t *testing.T) {
	dir := write(t, withSettings)
	_, policy, _ := invoke("--root", dir)
	target := filepath.Join(dir, "approvals.yml")

	// Missing.
	code, stdout, stderr := invoke("--root", dir, "--check", target)
	if code != exitStale || stdout != "" || !strings.Contains(stderr, "does not exist") {
		t.Errorf("missing: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// Up to date.
	if err := os.WriteFile(target, []byte(policy), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = invoke("--root", dir, "--check", target)
	if code != exitOK || stdout != "" || !strings.Contains(stderr, "is up to date") {
		t.Errorf("up to date: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// Out of date: here because an option asks for something else.
	code, stdout, stderr = invoke("--root", dir, "--code-review", "--check", target)
	if code != exitStale || stdout != "" || !strings.Contains(stderr, "is out of date") {
		t.Errorf("stale: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	// Not readable: a directory.
	code, _, stderr = invoke("--root", dir, "--check", dir)
	if code != exitUsage || stderr == "" {
		t.Errorf("unreadable: exit %d, stderr %q", code, stderr)
	}
}
