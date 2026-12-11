package claudeapprovals

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jdde/riskmap/internal/config"
	"github.com/jdde/riskmap/internal/eval"
	"github.com/jdde/riskmap/internal/glob"
)

const examples = "../../../tests/examples"

func parse(t *testing.T, rules string) *config.Config {
	t.Helper()
	cfg, err := config.Parse(config.FileName, []byte(rules))
	if err != nil {
		t.Fatalf("rule file is invalid: %v", err)
	}
	return cfg
}

// decide applies the rules to one path the way the documentation of Claude
// Approvals describes it: a rule applies if one of its patterns matches and
// none of its "!" items does, and of all rules that apply the strictest
// counts. The second result is false if no rule applies.
//
// Every pattern we write is also a valid Riskmap glob, so our own matcher
// can stand in for theirs. Whether theirs agrees in every detail is not
// something this test can show.
func decide(t *testing.T, rules []rule, path string) (Verdict, bool) {
	t.Helper()
	var result Verdict
	found := false
	for _, r := range rules {
		matched, removed := false, false
		for _, p := range r.paths {
			pattern, err := glob.Compile(strings.TrimPrefix(p, "!"))
			if err != nil {
				t.Fatalf("pattern %q: %v", p, err)
			}
			if !pattern.Match([]byte(path)) {
				continue
			}
			if strings.HasPrefix(p, "!") {
				removed = true
			} else {
				matched = true
			}
		}
		if !matched || removed {
			continue
		}
		if !found || r.verdict.atLeast(result) {
			result = r.verdict
		}
		found = true
	}
	return result, found
}

// The policy must ask for every file exactly what its risk level maps to.
// The paths are the files of each example project, the paths of its tests
// block and a few that only the default covers.
func TestSameResultAsRiskmap(t *testing.T) {
	for _, example := range []string{"nextjs-web", "laravel-api", "flutter-app"} {
		t.Run(example, func(t *testing.T) {
			root := filepath.Join(examples, example)
			data, err := os.ReadFile(filepath.Join(root, config.FileName))
			if err != nil {
				t.Fatal(err)
			}
			cfg := parse(t, string(data))
			verdicts := DefaultVerdicts()
			rules, _ := translate(cfg, verdicts)

			paths := []string{"unknown.txt", "some/deep/unknown.txt", ".riskmap.yml", "packages/a/.riskmap.yml"}
			for _, test := range cfg.Tests {
				paths = append(paths, test.Path)
			}
			err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					rel, _ := filepath.Rel(root, path)
					paths = append(paths, filepath.ToSlash(rel))
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}

			for _, path := range paths {
				level := eval.EvaluatePath(cfg, []byte(path)).Labels["risk"].Level
				got, found := decide(t, rules, path)
				if !found {
					t.Errorf("%s: no rule applies, riskmap says %s", path, level)
				} else if got != verdicts[level] {
					t.Errorf("%s: got %s, riskmap says %s which is %s", path, got, level, verdicts[level])
				}
			}
		})
	}
}

func TestExceptionWithoutAnotherRule(t *testing.T) {
	cfg := parse(t, `version: 1
default: { risk: high }
rules:
  - id: src
    match: ["src/**"]
    except: ["src/generated/**"]
    labels: { risk: low }
    reason: "Source"
  - id: docs
    match: ["docs/**"]
    labels: { risk: low }
    reason: "Docs"
  - id: docs-again
    match: ["docs/**"]
    labels: { risk: low }
    reason: "The same glob a second time"
`)
	verdicts := DefaultVerdicts()
	rules, warnings := translate(cfg, verdicts)
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %q", warnings)
	}
	for path, level := range map[string]string{
		"src/a.go":           "low",
		"src/generated/a.go": "high", // taken out of "src", no other rule: the default
		"docs/a.md":          "low",
		"other.txt":          "high",
	} {
		if got, found := decide(t, rules, path); !found || got != verdicts[level] {
			t.Errorf("%s: got %s (found %v), want %s", path, got, found, verdicts[level])
		}
	}
}

// A rule on "**" covers everything, so no default rule is written: it would
// only consist of "**" and "!**".
func TestRuleOnEverything(t *testing.T) {
	cfg := parse(t, `version: 1
default: { risk: high }
rules:
  - id: all
    match: ["**"]
    labels: { risk: medium }
    reason: "Everything"
`)
	policy, _ := Generate(cfg, Options{})
	if strings.Contains(policy, "riskmap default") {
		t.Errorf("unexpected default rule:\n%s", policy)
	}
	if !strings.Contains(policy, `paths: ["**"]`+"\n    verdict: { claude: comments, seats: 2 }") {
		t.Errorf("rule on ** is missing:\n%s", policy)
	}
}

func TestWarnings(t *testing.T) {
	var globs []string
	for i := 0; i < 300; i++ {
		globs = append(globs, fmt.Sprintf("%q", fmt.Sprintf("dir%d/**", i)))
	}
	cfg := parse(t, `version: 1
dimensions:
  domain: { type: set }
  protected: { type: flag }
default: { risk: high }
rules:
  - id: many
    match: [`+strings.Join(globs, ", ")+`]
    labels: { risk: low }
    reason: "Many"
  - id: no-risk
    match: ["x/**"]
    labels: { domain: [x] }
    reason: "Sets no risk"
`)
	policy, warnings := Generate(cfg, Options{Verdicts: map[string]Verdict{"high": {Claude: Approves, Seats: 0}}})
	all := strings.Join(warnings, "\n")
	for _, want := range []string{
		`risk "high" asks for less than "medium"`,
		`only "risk" has a counterpart: domain, protected`,
		`rule "no-risk" sets no risk`,
		`has 300 patterns, Claude Approvals allows 256`,
		`has 301 patterns`, // the default rule: "**" and one "!" item per glob
	} {
		if !strings.Contains(all, want) {
			t.Errorf("warning %q is missing in:\n%s", want, all)
		}
	}
	if strings.Contains(policy, "x/**") {
		t.Error("the rule without a risk was exported")
	}
}

func TestRender(t *testing.T) {
	cfg := parse(t, `version: 1
default: { risk: high }
rules:
  - id: docs
    match: ["docs/**"]
    labels: { risk: low }
    reason: 'Says "hello"'
`)
	observed, _ := Generate(cfg, Options{})
	for _, want := range []string{
		"version: 1\nmode: observe\nrules:\n",
		`  - purpose: "Says \"hello\" (risk: low, riskmap rule \"docs\")"` + "\n",
		`    paths: ["**", "!docs/**"]` + "\n",
		`    paths: [".riskmap.yml", "**/.riskmap.yml"]` + "\n",
		"No rule names claude/code_review",
	} {
		if !strings.Contains(observed, want) {
			t.Errorf("%q is missing in:\n%s", want, observed)
		}
	}
	if strings.Contains(observed, "advisory") {
		t.Errorf("unexpected advisory line:\n%s", observed)
	}

	live, _ := Generate(cfg, Options{
		Enforce:    true,
		CodeReview: true,
		Verdicts:   map[string]Verdict{"high": {Claude: Blocks}},
	})
	for _, want := range []string{
		"version: 1\nrules:\n",
		"This file enforces its rules",
		"    verdict: { claude: blocks }\n    advisory: [\"claude/code_review\"]\n",
		"#     high    { claude: blocks }\n",
	} {
		if !strings.Contains(live, want) {
			t.Errorf("%q is missing in:\n%s", want, live)
		}
	}
	if strings.Contains(live, "mode:") {
		t.Errorf("unexpected mode line:\n%s", live)
	}
}

func TestAtLeast(t *testing.T) {
	cases := []struct {
		a, b Verdict
		want bool
	}{
		{Verdict{Comments, 2}, Verdict{Approves, 2}, true},
		{Verdict{Approves, 2}, Verdict{Comments, 1}, false},
		{Verdict{Comments, 1}, Verdict{Comments, 2}, false},
		{Verdict{Comments, 2}, Verdict{Comments, 2}, true},
		{Verdict{Claude: Blocks}, Verdict{Comments, 16}, true},
		{Verdict{Comments, 16}, Verdict{Claude: Blocks}, false},
	}
	for _, c := range cases {
		if got := c.a.atLeast(c.b); got != c.want {
			t.Errorf("%s atLeast %s: got %v", c.a, c.b, got)
		}
	}
}

func TestParseVerdict(t *testing.T) {
	good := map[string]Verdict{
		"low=approves:0":     {Approves, 0},
		"medium=comments:16": {Comments, 16},
		"high=blocks":        {Claude: Blocks},
	}
	for input, want := range good {
		level, got, err := ParseVerdict(input)
		if err != nil || got != want || !strings.HasPrefix(input, level+"=") {
			t.Errorf("%s: got %q %s, %v", input, level, got, err)
		}
	}
	bad := map[string]string{
		"high":             "not of the form",
		"urgent=blocks":    "is not one of low, medium, high",
		"high=blocks:1":    "blocks takes no seats",
		"high=comments":    "seats must be a number",
		"high=comments:x":  "seats must be a number",
		"high=comments:-1": "seats must be a number",
		"high=comments:17": "seats must be a number",
		"high=rejects:1":   "is not one of approves, comments, blocks",
	}
	for input, want := range bad {
		if _, _, err := ParseVerdict(input); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want an error with %q", input, err, want)
		}
	}
}
