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
// Every pattern we write here is also a valid Riskmap glob, so our own
// matcher can stand in for theirs, with the one difference their
// documentation names: "dir/**" also matches the path "dir" itself. Whether
// theirs agrees in every other detail is not something this test can show.
func decide(t *testing.T, rules []rule, path string) (Verdict, bool) {
	t.Helper()
	var result Verdict
	found := false
	for _, r := range rules {
		matched, removed := false, false
		for _, p := range r.paths {
			source := strings.TrimPrefix(p, "!")
			pattern, err := glob.Compile(source)
			if err != nil {
				t.Fatalf("pattern %q: %v", p, err)
			}
			// In Claude Approvals "dir/**" also matches "dir" itself.
			dir, isDir := strings.CutSuffix(source, "/**")
			if !pattern.Match([]byte(path)) && !(isDir && dir == path) {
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
			rules, _, err := translate(cfg, verdicts)
			if err != nil {
				t.Fatal(err)
			}

			paths := []string{"unknown.txt", "some/deep/unknown.txt", ".riskmap.yml", "packages/a/.riskmap.yml"}
			for _, test := range cfg.Tests {
				paths = append(paths, test.Path)
			}
			// A symlink or submodule named like a folder that a rule names.
			for _, r := range cfg.Rules {
				for _, p := range append(r.Match, r.Except...) {
					if dir, found := strings.CutSuffix(p.String(), "/**"); found && !strings.ContainsAny(dir, "*?") {
						paths = append(paths, dir)
					}
				}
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
	rules, warnings, err := translate(cfg, verdicts)
	if err != nil || len(warnings) != 0 {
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
	policy, _, _ := Generate(cfg, Options{})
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
	policy, warnings, _ := Generate(cfg, Options{Verdicts: map[string]Verdict{"high": {Claude: Approves, Seats: 0}}})
	all := strings.Join(warnings, "\n")
	for _, want := range []string{
		`risk "high" asks for less than "medium"`,
		`only "risk" has a counterpart: domain, protected`,
		`riskmap rule "no-risk" sets no risk`,
		`has 300 patterns, Claude Approvals allows 256`,
		// The rule for the folders themselves: "!" items do not count, so
		// only it and "many" are over the limit.
		`A folder that a rule names with \"/**\", for the path of the folder itself, such as a symlink or a submodule (risk: high, riskmap default)" has 300 patterns`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("warning %q is missing in:\n%s", want, all)
		}
	}
	if strings.Contains(policy, "x/**") {
		t.Error("the rule without a risk was exported")
	}
	if strings.Contains(all, "has 301 patterns") {
		t.Error(`the "!" items of the default rule were counted as patterns`)
	}
}

func TestLimits(t *testing.T) {
	var globs []string
	for i := 0; i < 1100; i++ {
		globs = append(globs, fmt.Sprintf("%q", fmt.Sprintf("d%d/f", i)))
	}
	reason := strings.Repeat("long ", 210)
	var rules []string
	for i := 0; i < 520; i++ {
		rules = append(rules, fmt.Sprintf("  - { id: r%d, match: [\"r%d\"], labels: { risk: low }, reason: %q }", i, i, reason))
	}
	cfg := parse(t, `version: 1
default: { risk: high }
rules:
  - id: wide
    match: [`+strings.Join(globs, ", ")+`]
    labels: { risk: low }
    reason: "Wide"
`+strings.Join(rules, "\n")+"\n")
	_, warnings, err := Generate(cfg, Options{})
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(warnings, "\n")
	for _, want := range []string{
		"Claude Approvals allows 512: merge rules by hand",
		"Claude Approvals allows 1024 in a list",
		"characters, Claude Approvals allows 1000",
		"bytes, Claude Approvals allows 458752",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("warning %q is missing in:\n%s", want, all)
		}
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
	observed, _, _ := Generate(cfg, Options{})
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

	live, _, _ := Generate(cfg, Options{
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

// load reads a root rule file together with partial configs.
func load(t *testing.T, files map[string]string) *config.Config {
	t.Helper()
	data := map[string][]byte{}
	for name, content := range files {
		data[name] = []byte(content)
	}
	cfg, err := config.Load(data)
	if err != nil {
		t.Fatalf("rule files are invalid: %v", err)
	}
	return cfg
}

// The rules of a partial config become rules of the root policy, with the
// directory in front, and the policy decides as Riskmap does.
func TestPartialConfigs(t *testing.T) {
	cfg := load(t, map[string]string{
		".riskmap.yml": `version: 1
default: { risk: high }
rules:
  - id: docs
    match: ["**/*.md"]
    labels: { risk: low }
    reason: "Docs"
`,
		"apps/web/.riskmap.yml": `version: 1
rules:
  - id: ui
    match: ["src/**"]
    except: ["src/auth/**"]
    labels: { risk: medium }
    reason: "UI"
  - id: readme
    match: ["README.md"]
    labels: { risk: high }
    reason: "The readme is the contract here"
`,
	})
	verdicts := DefaultVerdicts()
	rules, _, err := translate(cfg, verdicts)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"README.md", "apps/web/README.md", "apps/web/src/a.tsx", "apps/web/src/auth/login.tsx",
		"apps/web/src", "apps/web/src/auth", "apps/other/src/a.tsx", "apps/web/.riskmap.yml", "x.txt",
	} {
		level := eval.EvaluatePath(cfg, []byte(path)).Labels["risk"].Level
		if got, found := decide(t, rules, path); !found || got != verdicts[level] {
			t.Errorf("%s: got %s (found %v), riskmap says %s", path, got, found, level)
		}
	}
}

func TestPattern(t *testing.T) {
	good := map[[2]string]string{
		{"", "docs/**"}:                 "docs/**",
		{"app/[id]", "**"}:              "app/[[]id]/**",
		{"app/{x}", "a.ts"}:             `app/\{x\}/a.ts`,
		{"", "@types/**"}:               `\@types/**`,
		{"@scope/pkg", "src/**"}:        `\@scope/pkg/src/**`,
		{"!odd", "a"}:                   `\!odd/a`,
		{"packages/@scope", "index.ts"}: "packages/@scope/index.ts",
	}
	for in, want := range good {
		if got, err := pattern(in[0], in[1]); err != nil || got != want {
			t.Errorf("pattern(%q, %q) = %q, %v; want %q", in[0], in[1], got, err, want)
		}
	}
	for _, dir := range []string{"a*b", "what?", `back\slash`} {
		if _, err := pattern(dir, "x"); err == nil {
			t.Errorf("pattern(%q): no error", dir)
		}
	}
	if got := quote(`app/\{x\}/it's`); got != `'app/\{x\}/it''s'` {
		t.Errorf("quote: %s", got)
	}
	if got := quote(`say "hi"`); got != `"say \"hi\""` {
		t.Errorf("quote: %s", got)
	}
}

func TestGenerateError(t *testing.T) {
	cfg := load(t, map[string]string{
		".riskmap.yml":    "version: 1\ndefault: { risk: high }\nrules: []\n",
		"a?/.riskmap.yml": "version: 1\nrules: [{ match: [x], labels: { risk: low }, reason: X }]\n",
	})
	if _, _, err := Generate(cfg, Options{}); err == nil || !strings.Contains(err.Error(), `a?/.riskmap.yml: the directory "a?"`) {
		t.Errorf("got %v", err)
	}
}

// Folders named with "/**" in match and except, as one path and with a
// wildcard. Where the folder is one path the result is exact; with a
// wildcard it may ask for more, never for less.
func TestFolders(t *testing.T) {
	cfg := parse(t, `version: 1
default: { risk: high }
rules:
  - id: lib
    match: ["lib/**"]
    except: ["lib/gen/**", "lib/*/tmp/**"]
    labels: { risk: medium }
    reason: "Library"
  - id: vendored
    match: ["vendor/**", "vendor"]
    labels: { risk: low }
    reason: "Vendored code, also as a submodule"
  - id: apps
    match: ["apps/*/src/**"]
    labels: { risk: low }
    reason: "Apps"
  - id: open
    match: ["tools/**"]
    except: ["tools/secret/**"]
    labels: { risk: low }
    reason: "Tools"
  - id: secret-again
    match: ["tools/secret"]
    labels: { risk: medium }
    reason: "The folder path of the secret tools"
  - id: ci
    match: [".github/**"]
    labels: { risk: high }
    reason: "At the level of the default"
`)
	verdicts := DefaultVerdicts()
	rules, _, err := translate(cfg, verdicts)
	if err != nil {
		t.Fatal(err)
	}
	// A rule at the level of the default gives its folder the default by
	// itself: it needs no "!.github" and no folder rule.
	for _, r := range rules {
		if contains(r.paths, "!.github") || contains(r.paths, ".github") {
			t.Errorf("rule %q names the folder .github: %v", r.purpose, r.paths)
		}
	}
	exact := []string{"lib", "lib/gen", "lib/a.go", "lib/gen/a.go", "vendor", "vendor/x", "tools", "tools/secret", "tools/secret/a", "other", ".github", ".github/x.yml"}
	for _, path := range exact {
		level := eval.EvaluatePath(cfg, []byte(path)).Labels["risk"].Level
		if got, found := decide(t, rules, path); !found || got != verdicts[level] {
			t.Errorf("%s: got %s (found %v), riskmap says %s", path, got, found, level)
		}
	}
	for _, path := range []string{"apps/web/src", "lib/x/tmp", "apps/web/src/a.ts"} {
		level := eval.EvaluatePath(cfg, []byte(path)).Labels["risk"].Level
		if got, found := decide(t, rules, path); !found || !got.atLeast(verdicts[level]) {
			t.Errorf("%s: got %s (found %v), riskmap says %s: asks for less", path, got, found, level)
		}
	}
}

func TestSettings(t *testing.T) {
	cfg := parse(t, `version: 1
default: { risk: high }
rules: []
x-claude-approvals:
  verdicts: { low: "approves:0", high: blocks }
  enforce: true
  code-review: true
`)
	opt, err := Settings(cfg)
	want := Options{Verdicts: map[string]Verdict{"low": {Approves, 0}, "high": {Claude: Blocks}}, Enforce: true, CodeReview: true}
	if err != nil || fmt.Sprint(opt) != fmt.Sprint(want) {
		t.Errorf("got %+v, %v", opt, err)
	}

	if opt, err := Settings(parse(t, "version: 1\ndefault: { risk: high }\nrules: []\n")); err != nil || opt.Verdicts != nil || opt.Enforce || opt.CodeReview {
		t.Errorf("without settings: %+v, %v", opt, err)
	}

	bad := map[string]string{
		"[1]":                              "5:21: x-claude-approvals: must be a mapping",
		"{ verdicts: [x] }":                "verdicts must be a mapping",
		"{ verdicts: { low: [x] } }":       `the verdict of "low" must be text`,
		"{ verdicts: { urgent: blocks } }": `"urgent" is not one of low, medium, high`,
		"{ enforce: yes }":                 "enforce must be true or false",
		"{ code-review: [true] }":          "code-review must be true or false",
		"{ mode: observe }":                `unknown key "mode"`,
	}
	for settings, want := range bad {
		cfg := parse(t, "version: 1\ndefault: { risk: high }\nrules: []\n\nx-claude-approvals: "+settings+"\n")
		if _, err := Settings(cfg); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", settings, err, want)
		}
	}
}
