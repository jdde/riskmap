// Package claudeapprovals writes a policy file for Claude Approvals
// (.claude/approvals.yml) from a rule file.
//
// Claude Approvals is a product of Anthropic and its format is proprietary.
// This package is a beta: the file it writes is a starting point that a
// person edits further, not a finished policy, and it has not been loaded by
// Claude Approvals itself yet. What we know about the target format comes
// from its documentation, https://code.claude.com/docs/en/approvals-policy
// (read on 2026-12-07), and from the claude-approvals skill that ships with
// Claude Code 2.1.345 (read on 2026-12-12).
//
// The translation rests on one thing both formats share: every matching rule
// counts and the strictest wins. So each rule of the rule file becomes one
// rule of the policy, and the result stays the same as long as a higher risk
// level never maps to a milder verdict.
package claudeapprovals

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/jdde/riskmap/internal/config"
	"github.com/jdde/riskmap/internal/eval"
)

// FileName is where Claude Approvals expects the policy, relative to the
// root of the repository.
const FileName = ".claude/approvals.yml"

// Values of Verdict.Claude, mildest first.
const (
	Approves = "approves" // Claude may approve once the seats are filled
	Comments = "comments" // Claude never approves
	Blocks   = "blocks"   // the check fails, whoever approves
)

// MaxSeats is the highest number of people a rule can ask for.
const MaxSeats = 16

// Limits of a policy file. Past them Claude Approvals refuses the file.
const (
	maxPatterns = 256  // patterns in the "paths" of one rule, "!" items not counted
	maxEntries  = 1024 // entries in one list, "!" items counted
	maxPurpose  = 1000 // characters of a "purpose"
	maxRules    = 512  // rules in a file
	maxBytes    = 448 << 10
)

// Verdict is what a rule of the policy asks for.
type Verdict struct {
	Claude string
	// Seats is the number of people who must approve. The author of the pull
	// request fills one seat, so 2 means the author and one more person.
	// Not used with Blocks.
	Seats int
}

// String formats a verdict the way the policy file writes it.
func (v Verdict) String() string {
	if v.Claude == Blocks {
		return "{ claude: blocks }"
	}
	return fmt.Sprintf("{ claude: %s, seats: %d }", v.Claude, v.Seats)
}

// atLeast reports whether v asks for as much as other, or more.
func (v Verdict) atLeast(other Verdict) bool {
	rank := map[string]int{Approves: 0, Comments: 1, Blocks: 2}
	if rank[v.Claude] < rank[other.Claude] {
		return false
	}
	return v.Claude == Blocks || v.Seats >= other.Seats
}

// DefaultVerdicts returns the verdict for each risk level that is used
// unless the caller says otherwise.
func DefaultVerdicts() map[string]Verdict {
	return map[string]Verdict{
		"low":    {Claude: Approves, Seats: 1}, // the author alone, and Claude approves
		"medium": {Claude: Comments, Seats: 2}, // the author and one more person
		"high":   {Claude: Comments, Seats: 3}, // the author and two more people
	}
}

// ParseVerdict reads the form LEVEL=CLAUDE:SEATS, for example
// "high=comments:2", or LEVEL=blocks.
func ParseVerdict(s string) (level string, v Verdict, err error) {
	// Go note: strings.Cut splits at the first separator and reports whether
	// it was there.
	level, rest, found := strings.Cut(s, "=")
	if !found {
		return "", Verdict{}, fmt.Errorf("%q is not of the form LEVEL=CLAUDE:SEATS, for example high=comments:2", s)
	}
	if !contains(config.RiskLevels(), level) {
		return "", Verdict{}, fmt.Errorf("%q is not one of %s", level, strings.Join(config.RiskLevels(), ", "))
	}
	claude, seats, hasSeats := strings.Cut(rest, ":")
	switch claude {
	case Blocks:
		if hasSeats {
			return "", Verdict{}, fmt.Errorf("%q: blocks takes no seats", s)
		}
		return level, Verdict{Claude: Blocks}, nil
	case Approves, Comments:
		n, convErr := strconv.Atoi(seats)
		if convErr != nil || n < 0 || n > MaxSeats {
			return "", Verdict{}, fmt.Errorf("%q: the seats must be a number from 0 to %d", s, MaxSeats)
		}
		return level, Verdict{Claude: claude, Seats: n}, nil
	}
	return "", Verdict{}, fmt.Errorf("%q: %q is not one of approves, comments, blocks", s, claude)
}

// Options controls what Generate writes.
type Options struct {
	// Verdicts maps each risk level to a verdict. A level that is missing
	// gets the one from DefaultVerdicts.
	Verdicts map[string]Verdict
	// Enforce leaves out "mode: observe", so the policy decides as soon as
	// it is on the default branch.
	Enforce bool
	// CodeReview names Claude's Code Review on every rule. Without it,
	// Code Review no longer starts by itself once the policy exists.
	CodeReview bool
}

// ExtensionKey is the key in the rule file under which the settings of the
// exporter live. Keys that start with "x-" are ignored by the evaluation
// (section 2.1 of the spec), and the rule file protects itself (section 7),
// so the settings are as well guarded as the rules they translate.
const ExtensionKey = "x-claude-approvals"

// Settings reads the options written in the rule file under ExtensionKey:
//
//	x-claude-approvals:
//	  verdicts: { low: "approves:1", medium: "comments:2", high: "blocks" }
//	  enforce: false
//	  code-review: false
//
// Every key is optional. Without ExtensionKey the result is the zero Options.
// Errors name the position in the rule file.
func Settings(cfg *config.Config) (Options, error) {
	var opt Options
	n, present := cfg.Extensions[ExtensionKey]
	if !present {
		return opt, nil
	}
	at := func(n *yaml.Node, format string, args ...any) error {
		return fmt.Errorf("%s:%d:%d: %s: %s", cfg.File, n.Line, n.Column, ExtensionKey, fmt.Sprintf(format, args...))
	}
	if n.Kind != yaml.MappingNode {
		return opt, at(n, "must be a mapping")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		switch key.Value {
		case "verdicts":
			if value.Kind != yaml.MappingNode {
				return opt, at(value, "verdicts must be a mapping from a risk level to a verdict")
			}
			opt.Verdicts = map[string]Verdict{}
			for j := 0; j+1 < len(value.Content); j += 2 {
				level, verdict := value.Content[j], value.Content[j+1]
				if verdict.Kind != yaml.ScalarNode {
					return opt, at(verdict, "the verdict of %q must be text such as \"comments:2\"", level.Value)
				}
				parsed, v, err := ParseVerdict(level.Value + "=" + verdict.Value)
				if err != nil {
					return opt, at(level, "%v", err)
				}
				opt.Verdicts[parsed] = v
			}
		case "enforce", "code-review":
			var b bool
			if value.Kind != yaml.ScalarNode || value.ShortTag() != "!!bool" || value.Decode(&b) != nil {
				return opt, at(value, "%s must be true or false", key.Value)
			}
			if key.Value == "enforce" {
				opt.Enforce = b
			} else {
				opt.CodeReview = b
			}
		default:
			return opt, at(key, "unknown key %q (allowed: verdicts, enforce, code-review)", key.Value)
		}
	}
	return opt, nil
}

// rule is one rule of the policy file.
type rule struct {
	purpose string
	paths   []string
	verdict Verdict
}

// Generate returns the content of the policy file and warnings about what
// the translation could not carry over. The error is set if the rule files
// cannot be translated at all.
func Generate(cfg *config.Config, opt Options) (policy string, warnings []string, err error) {
	levels := config.RiskLevels()
	verdicts := DefaultVerdicts()
	for level, v := range opt.Verdicts {
		verdicts[level] = v
	}
	for i := 1; i < len(levels); i++ {
		if !verdicts[levels[i]].atLeast(verdicts[levels[i-1]]) {
			warnings = append(warnings, fmt.Sprintf(
				"risk %q asks for less than %q: a file at the higher level is then easier to merge",
				levels[i], levels[i-1]))
		}
	}
	rules, more, err := translate(cfg, verdicts)
	if err != nil {
		return "", nil, err
	}
	policy = render(rules, verdicts, opt)
	warnings = append(warnings, more...)
	if len(policy) > maxBytes {
		warnings = append(warnings, fmt.Sprintf("the policy has %d bytes, Claude Approvals allows %d", len(policy), maxBytes))
	}
	return policy, warnings, nil
}

// pattern writes a glob of a rule file, which is relative to dir, as a pattern
// of the policy file, which is relative to the root.
//
// Both dialects anchor a pattern at the whole path, "*" stays in one folder
// and "**" is a whole segment, so "src/**" in "apps/api" becomes
// "apps/api/src/**". A glob of a rule file holds none of the characters that
// Claude Approvals treats specially (brackets, braces, "!", backslash), but
// a directory name can. Brackets and braces in it are escaped the way the
// documentation says; "*", "?" and a backslash cannot be, so the error is set.
// A pattern that starts with "@" or "!" gets a backslash in front, or it would
// name a local or leave files out.
func pattern(dir, glob string) (string, error) {
	if strings.ContainsAny(dir, `*?\`) {
		return "", fmt.Errorf("the directory %q holds \"*\", \"?\" or a backslash, which a pattern of Claude Approvals cannot match literally", dir)
	}
	if dir != "" {
		escaped := strings.NewReplacer("[", "[[]", "{", `\{`, "}", `\}`).Replace(dir)
		glob = escaped + "/" + glob
	}
	if strings.HasPrefix(glob, "@") || strings.HasPrefix(glob, "!") {
		glob = `\` + glob
	}
	return glob, nil
}

// translate turns the rules of the rule files into rules of the policy. The
// rules of a partial config become rules of the root policy with their
// directory in front of each glob, because a policy file in a subdirectory of
// Claude Approvals replaces the rules above it instead of adding to them.
//
// One difference between the dialects needs care. In Claude Approvals
// "dir/**" also matches the path "dir" itself, such as a symlink or a
// submodule; in Riskmap it matches only what is below dir. Where the folder
// is one path ("app/Models"), the rules below come out exactly as Riskmap
// decides. Where its glob has "*" or "?", they can ask for too much there,
// never for too little.
func translate(cfg *config.Config, verdicts map[string]Verdict) (rules []rule, warnings []string, err error) {
	levels := config.RiskLevels()
	var others []string
	for _, d := range cfg.Dimensions {
		if d.Name != "risk" {
			others = append(others, d.Name)
		}
	}
	if len(others) > 0 {
		warnings = append(warnings, fmt.Sprintf("not exported, because only \"risk\" has a counterpart: %s", strings.Join(others, ", ")))
	}

	// covered collects the patterns of all rules. A path that none of them
	// matches gets the default.
	var covered []string
	// coveredForSure are the patterns of rules without "except": whatever
	// they match has a rule.
	var coveredForSure []string
	// folders are folders named with "/**" that need the default for their
	// own path. takenOut maps a risk level to folders that an exception takes
	// out of a rule of that level in Claude Approvals but not in Riskmap.
	var folders []string
	takenOut := map[string][]string{}
	def := cfg.Default["risk"].Level

	for _, r := range cfg.Rules {
		name := fmt.Sprintf("riskmap rule %q", r.ID)
		if r.File != cfg.File {
			name += " in " + r.File
		}
		risk, present := r.Labels["risk"]
		if !present {
			warnings = append(warnings, fmt.Sprintf("%s sets no risk and is left out; its paths get the default", name))
			continue
		}
		var paths, removed []string
		for _, p := range r.Match {
			g, err := pattern(r.Dir, p.String())
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", r.File, err)
			}
			paths = append(paths, g)
			covered = appendNew(covered, g)
			if len(r.Except) == 0 {
				coveredForSure = appendNew(coveredForSure, g)
			}
			// Claude Approvals applies this rule to the folder itself,
			// Riskmap only if another glob of the rule matches it. And the
			// default rule leaves the folder out.
			if dir, path, literal, isFolder := folder(r, p.String()); isFolder {
				switch {
				case !literal:
					// The folders cannot be listed. They get the default as
					// well, which can ask for too much, never for too little.
					folders = appendNew(folders, dir)
				case matchedByARule(cfg, path):
					// Riskmap gives the folder what the rules that match it
					// give. This rule must not add to that.
					if !applies(r, path) {
						removed = appendNew(removed, "!"+dir)
					}
				case risk.Level != def:
					// No rule matches the folder, so Riskmap gives it the
					// default. Without a rule of that level there is none.
					removed = appendNew(removed, "!"+dir)
					folders = appendNew(folders, dir)
				}
				// Otherwise the rule has the level of the default and gives
				// the folder exactly what Riskmap gives it.
			}
		}
		for _, p := range r.Except {
			// The directory was checked with the globs of "match".
			g, _ := pattern(r.Dir, p.String())
			paths = append(paths, "!"+g)
			if dir, path, literal, isFolder := folder(r, p.String()); isFolder && (!literal || applies(r, path)) {
				// Claude Approvals takes the folder itself out of the rule as
				// well, Riskmap does not.
				takenOut[risk.Level] = appendNew(takenOut[risk.Level], dir)
			}
		}
		purpose := fmt.Sprintf("%s (risk: %s, %s)", r.Reason, risk.Level, name)
		rules = append(rules, rule{purpose: purpose, paths: append(paths, removed...), verdict: verdicts[risk.Level]})
	}
	for _, level := range levels {
		if len(takenOut[level]) > 0 {
			rules = append(rules, rule{
				purpose: fmt.Sprintf("A folder that an exception names with \"/**\", for the path of the folder itself, such as a symlink or a submodule: an exception takes it out of its rule here, not in Riskmap (risk: %s)", level),
				paths:   takenOut[level],
				verdict: verdicts[level],
			})
		}
	}

	// The default. In the rule file it applies where no rule matches. Here
	// every matching rule counts, so a plain "**" would put the default on
	// top of every other rule. It has to leave out what the rules cover.
	if !contains(covered, "**") {
		rules = append(rules, rule{
			purpose: fmt.Sprintf("Everything no other rule covers (risk: %s, riskmap default)", def),
			paths:   append([]string{"**"}, negate(covered)...),
			verdict: verdicts[def],
		})
	}
	// A path that "except" takes out of a rule is left out of the rule above
	// as well, because the glob of its rule still matches it. Unless another
	// rule covers it, it would get no requirement at all. This rule can ask
	// for too much (when the other rule has an "except" of its own), never
	// for too little.
	//
	// An exception that repeats the glob of such a rule word for word is
	// covered for sure and needs nothing. That is the usual case: "ui"
	// leaves out the tests that "tests" matches.
	var open, openRemoved []string
	for _, r := range cfg.Rules {
		for _, p := range r.Except {
			g, _ := pattern(r.Dir, p.String())
			if contains(coveredForSure, g) || contains(open, g) {
				continue
			}
			open = append(open, g)
			// The folder itself is not taken out of anything in Riskmap.
			if dir, path, literal, isFolder := folder(r, p.String()); isFolder && literal && matchedByARule(cfg, path) {
				openRemoved = appendNew(openRemoved, "!"+dir)
			}
		}
	}
	if len(open) > 0 && !contains(coveredForSure, "**") {
		paths := append(append(open, negate(coveredForSure)...), openRemoved...)
		rules = append(rules, rule{
			purpose: fmt.Sprintf("Paths an exception takes out of a rule, unless another rule covers them (risk: %s, riskmap default)", def),
			paths:   paths,
			verdict: verdicts[def],
		})
	}
	// The folders themselves, where Riskmap gives them the default.
	if len(folders) > 0 && !contains(coveredForSure, "**") {
		rules = append(rules, rule{
			purpose: fmt.Sprintf("A folder that a rule names with \"/**\", for the path of the folder itself, such as a symlink or a submodule (risk: %s, riskmap default)", def),
			paths:   folders,
			verdict: verdicts[def],
		})
	}

	// Self-protection (section 7 of the spec): the rule file is fixed at the
	// strictest level. Claude Approvals protects its own files, not ours.
	strictest := levels[len(levels)-1]
	rules = append(rules, rule{
		purpose: fmt.Sprintf("The Riskmap rule file decides the risk of every other file (risk: %s)", strictest),
		paths:   []string{config.FileName, "**/" + config.FileName},
		verdict: verdicts[strictest],
	})

	if len(rules) > maxRules {
		warnings = append(warnings, fmt.Sprintf("the policy has %d rules, Claude Approvals allows %d: merge rules by hand", len(rules), maxRules))
	}
	for _, r := range rules {
		positive := 0
		for _, p := range r.paths {
			if !strings.HasPrefix(p, "!") {
				positive++
			}
		}
		if positive > maxPatterns {
			warnings = append(warnings, fmt.Sprintf(
				"the rule %s has %d patterns, Claude Approvals allows %d: shorten it by hand",
				strconv.Quote(r.purpose), positive, maxPatterns))
		}
		if len(r.paths) > maxEntries {
			warnings = append(warnings, fmt.Sprintf(
				"the paths of the rule %s have %d entries, Claude Approvals allows %d in a list: shorten them by hand",
				strconv.Quote(r.purpose), len(r.paths), maxEntries))
		}
		if n := utf8.RuneCountInString(r.purpose); n > maxPurpose {
			warnings = append(warnings, fmt.Sprintf(
				"the purpose %s has %d characters, Claude Approvals allows %d: shorten the reason in the rule file",
				strconv.Quote(r.purpose[:40]+"..."), n, maxPurpose))
		}
	}

	return rules, warnings, nil
}

// render writes the policy file as text. We write the YAML ourselves instead
// of using the library, so that comments and layout come out as intended.
func render(rules []rule, verdicts map[string]Verdict, opt Options) string {
	// Go note: strings.Builder collects text piece by piece, like a
	// StringBuffer in Dart.
	var b strings.Builder
	b.WriteString("# Generated by riskmap-to-claude-approvals (beta) from " + config.FileName + ".\n")
	b.WriteString("# A starting point to edit by hand, not a finished policy. Before you merge it:\n")
	b.WriteString("#\n")
	if opt.Enforce {
		b.WriteString("# - This file enforces its rules as soon as it is on the default branch.\n")
	} else {
		b.WriteString("# - \"mode: observe\" means nothing is enforced yet. Delete that line to go live.\n")
	}
	b.WriteString("# - Each risk level became one verdict:\n")
	for _, level := range config.RiskLevels() {
		fmt.Fprintf(&b, "#     %-7s %s\n", level, verdicts[level])
	}
	b.WriteString("#   \"seats\" counts the author: 2 is the author and one more person.\n")
	b.WriteString("#   Change the mapping under " + ExtensionKey + " in " + config.FileName + ".\n")
	b.WriteString("#   Do not ask for more people than have write access, or nothing can merge.\n")
	b.WriteString("# - Only \"risk\" is exported. Other dimensions have no counterpart.\n")
	if opt.CodeReview {
		b.WriteString("# - Every rule names claude/code_review, so Claude's Code Review runs on\n")
		b.WriteString("#   every pull request. These reviews are billed, also while the file observes.\n")
	} else {
		b.WriteString("# - No rule names claude/code_review. Once a policy file exists, Code Review\n")
		b.WriteString("#   starts by itself only where a rule names it. Set code-review: true\n")
		b.WriteString("#   under " + ExtensionKey + " to add it to every rule (these reviews are billed).\n")
	}
	b.WriteString("# - Format: https://code.claude.com/docs/en/approvals-policy\n")
	b.WriteString("version: 1\n")
	if !opt.Enforce {
		b.WriteString("mode: observe\n")
	}
	b.WriteString("rules:\n")
	for _, r := range rules {
		fmt.Fprintf(&b, "  - purpose: %s\n", strconv.Quote(r.purpose))
		if len(r.paths) <= 3 {
			quoted := make([]string, len(r.paths))
			for i, p := range r.paths {
				quoted[i] = quote(p)
			}
			fmt.Fprintf(&b, "    paths: [%s]\n", strings.Join(quoted, ", "))
		} else {
			b.WriteString("    paths:\n")
			for _, p := range r.paths {
				fmt.Fprintf(&b, "      - %s\n", quote(p))
			}
		}
		fmt.Fprintf(&b, "    verdict: %s\n", r.verdict)
		if opt.CodeReview {
			b.WriteString("    advisory: [\"claude/code_review\"]\n")
		}
	}
	return b.String()
}

// folder looks at a glob of rule r that ends in "/**". It returns the folder
// as a pattern of the policy, the folder as a path relative to the root,
// whether that pattern is one path (no "*" or "?"), and whether the glob ends
// in "/**" at all. A glob "**" or "**/**" names no folder.
func folder(r config.Rule, glob string) (dir, path string, literal, isFolder bool) {
	d, found := strings.CutSuffix(glob, "/**")
	if !found || d == "**" {
		return "", "", false, false
	}
	// The directory of the rule was checked when its globs were translated.
	dir, _ = pattern(r.Dir, d)
	return dir, config.Join(r.Dir, d), !strings.ContainsAny(d, "*?"), true
}

// applies reports whether rule r applies to the path in Riskmap.
func applies(r config.Rule, path string) bool {
	_, matched := eval.MatchRule(r, []byte(path))
	return matched
}

// matchedByARule reports whether a rule of the rule files that sets a risk
// matches the path.
func matchedByARule(cfg *config.Config, path string) bool {
	for _, r := range cfg.Rules {
		if _, present := r.Labels["risk"]; !present {
			continue
		}
		if applies(r, path) {
			return true
		}
	}
	return false
}

// quote writes a pattern as a YAML string. A pattern with a backslash goes in
// single quotes, as the documentation of Claude Approvals writes it, so that
// the backslash reaches the pattern as it is. Everything else goes in double
// quotes.
func quote(p string) string {
	if strings.Contains(p, `\`) {
		return "'" + strings.ReplaceAll(p, "'", "''") + "'"
	}
	return strconv.Quote(p)
}

// negate turns each glob into an item that takes its files out of a rule.
func negate(globs []string) []string {
	out := make([]string, len(globs))
	for i, g := range globs {
		out[i] = "!" + g
	}
	return out
}

// appendNew appends s unless the list already has it.
func appendNew(list []string, s string) []string {
	if contains(list, s) {
		return list
	}
	return append(list, s)
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}
