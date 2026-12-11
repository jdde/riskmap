package main

import (
	"bytes"
	"os"
	"path/filepath"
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
		`paths: ["docs/**", "README.md"]` + "\n    verdict: { claude: approves, seats: 1 }",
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
