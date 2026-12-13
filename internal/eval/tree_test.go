package eval

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jdde/riskmap/internal/config"
)

// show writes findings one per line, as "level check rule glob line:column".
func show(findings []Finding) string {
	var lines []string
	for _, f := range findings {
		lines = append(lines, fmt.Sprintf("%s %s %s %s %s %d:%d", f.Level, f.Check, f.File, f.Rule, f.Glob, f.Line, f.Column))
	}
	return strings.Join(lines, "\n")
}

func toPaths(list ...string) [][]byte {
	var out [][]byte
	for _, p := range list {
		out = append(out, []byte(p))
	}
	return out
}

func TestCheckTree(t *testing.T) {
	cfg, err := config.Load(map[string][]byte{
		".riskmap.yml": []byte(`version: 1
dimensions:
  domain: { type: set }
  owned:  { type: flag }
default: { risk: high }
rules:
  - id: docs
    match: ["docs/**", "Guides/**"]
    except: ["docs/generated/**", "docs/never/**"]
    labels: { risk: low, domain: [docs] }
    reason: "Docs"
  - id: all-docs
    match: ["**/*.md"]
    labels: { risk: medium, domain: [docs, text] }
    reason: "Text, stricter than docs"
  - id: alone
    match: ["src/**"]
    labels: { risk: medium }
    reason: "The only rule on src"
  - id: flagged
    match: ["src/core/**"]
    labels: { owned: true }
    reason: "A flag nobody else sets"
  - id: flagged-again
    match: ["src/core/*.go"]
    labels: { owned: true, risk: low }
    reason: "Covered by flagged and alone"
`),
		"apps/web/.riskmap.yml": []byte(`version: 1
rules:
  - id: ui
    match: ["*.tsx", "missing/**"]
    labels: { risk: low }
    reason: "UI"
`),
	})
	if err != nil {
		t.Fatal(err)
	}
	files := toPaths("docs/a.md", "docs/generated/b.md", "guides/c.md", "src/core/x.go", "src/y.go", "apps/web/page.tsx", "apps/web/sub/deep.tsx")

	// "flagged" and "flagged-again" cover each other: each one alone could
	// go. A finding about a whole rule has a line, but no column.
	want := `warning unmatched-glob .riskmap.yml docs Guides/** 8:24
note ineffective-except .riskmap.yml docs docs/never/** 9:35
note covered-rule .riskmap.yml docs  7:0
note covered-rule .riskmap.yml flagged  20:0
note covered-rule .riskmap.yml flagged-again  24:0
warning unmatched-glob apps/web/.riskmap.yml ui missing/** 4:22`
	findings := CheckTree(cfg, files, false)
	if got := show(findings); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// The message says where a glob of a partial config looked, and names a
	// file that matches if case is ignored.
	for _, f := range findings {
		switch f.Glob {
		case "Guides/**":
			if !strings.Contains(f.Message, `it would match "guides/c.md" if case were ignored`) {
				t.Errorf("no hint about case: %s", f.Message)
			}
		case "missing/**":
			if !strings.Contains(f.Message, "matches no file below apps/web/") || strings.Contains(f.Message, "case") {
				t.Errorf("message: %s", f.Message)
			}
		}
	}

	// With strict, a glob without a match is an error. An exception that
	// takes no file out stays a note.
	strict := CheckTree(cfg, files, true)
	if strict[0].Level != LevelError || strict[1].Level != LevelNote {
		t.Errorf("strict:\n%s", show(strict))
	}

	// Without files every glob is unmatched and no rule is covered.
	if got := CheckTree(cfg, nil, false); len(got) != 10 {
		t.Errorf("no files:\n%s", show(got))
	}
}

func TestCheckFile(t *testing.T) {
	if got := CheckFile(parse(t, rules)); len(got) != 0 {
		t.Errorf("a high default: %s", show(got))
	}
	mild := CheckFile(parse(t, "version: 1\ndefault: { risk: medium }\nrules: []\n"))
	if len(mild) != 1 || mild[0].Check != CheckMildDefault || mild[0].Level != LevelWarning ||
		!strings.Contains(mild[0].Message, `the default is risk "medium"`) {
		t.Errorf("a medium default: %+v", mild)
	}
}

func TestCovers(t *testing.T) {
	cfg := parse(t, rules)
	cases := []struct {
		have, want config.Labels
		covers     bool
	}{
		{config.Labels{"risk": {Level: "high"}}, config.Labels{"risk": {Level: "low"}}, true},
		{config.Labels{"risk": {Level: "low"}}, config.Labels{"risk": {Level: "high"}}, false},
		{config.Labels{}, config.Labels{"risk": {Level: "low"}}, false},
		{config.Labels{"domain": {Set: []string{"a", "b"}}}, config.Labels{"domain": {Set: []string{"a"}}}, true},
		{config.Labels{"domain": {Set: []string{"a"}}}, config.Labels{"domain": {Set: []string{"a", "c"}}}, false},
		{config.Labels{"protected": {Flag: false}}, config.Labels{"protected": {Flag: true}}, false},
		{config.Labels{"protected": {Flag: true}}, config.Labels{"protected": {Flag: false}}, true},
	}
	for i, c := range cases {
		if got := covers(cfg, c.have, c.want); got != c.covers {
			t.Errorf("case %d: covers = %v", i, got)
		}
	}
}
