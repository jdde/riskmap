// Package claudeapprovals writes a policy file for Claude Approvals
// (.claude/approvals.yml) from a rule file.
//
// Claude Approvals is a product of Anthropic and its format is proprietary.
// This package is a beta: the file it writes is a starting point that a
// person edits further, not a finished policy. What we know about the target
// format comes from its documentation,
// https://code.claude.com/docs/en/approvals-policy, read on 2026-12-07.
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

	"github.com/jdde/riskmap/internal/config"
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

// maxPatterns is the highest number of patterns in the "paths" of one rule.
const maxPatterns = 256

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

// rule is one rule of the policy file.
type rule struct {
	purpose string
	paths   []string
	verdict Verdict
}

// Generate returns the content of the policy file and warnings about what
// the translation could not carry over.
func Generate(cfg *config.Config, opt Options) (policy string, warnings []string) {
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
	rules, more := translate(cfg, verdicts)
	return render(rules, verdicts, opt), append(warnings, more...)
}

// translate turns the rules of the rule file into rules of the policy.
func translate(cfg *config.Config, verdicts map[string]Verdict) (rules []rule, warnings []string) {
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

	// covered collects the globs of all rules. A path that none of them
	// matches gets the default.
	var covered []string
	// excepted collects the globs under "except". coveredForSure are the
	// globs of rules without "except": whatever they match has a rule.
	var excepted, coveredForSure []string

	for _, r := range cfg.Rules {
		risk, present := r.Labels["risk"]
		if !present {
			warnings = append(warnings, fmt.Sprintf("rule %q sets no risk and is left out; its paths get the default", r.ID))
			continue
		}
		var paths []string
		for _, p := range r.Match {
			paths = append(paths, p.String())
			covered = appendNew(covered, p.String())
			if len(r.Except) == 0 {
				coveredForSure = appendNew(coveredForSure, p.String())
			}
		}
		for _, p := range r.Except {
			paths = append(paths, "!"+p.String())
			excepted = appendNew(excepted, p.String())
		}
		purpose := fmt.Sprintf("%s (risk: %s, riskmap rule %q)", r.Reason, risk.Level, r.ID)
		rules = append(rules, rule{purpose: purpose, paths: paths, verdict: verdicts[risk.Level]})
	}

	// The default. In the rule file it applies where no rule matches. Here
	// every matching rule counts, so a plain "**" would put the default on
	// top of every other rule. It has to leave out what the rules cover.
	def := cfg.Default["risk"].Level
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
	var open []string
	for _, g := range excepted {
		if !contains(coveredForSure, g) {
			open = append(open, g)
		}
	}
	if len(open) > 0 && !contains(coveredForSure, "**") {
		rules = append(rules, rule{
			purpose: fmt.Sprintf("Paths an exception takes out of a rule, unless another rule covers them (risk: %s, riskmap default)", def),
			paths:   append(open, negate(coveredForSure)...),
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

	for _, r := range rules {
		if len(r.paths) > maxPatterns {
			warnings = append(warnings, fmt.Sprintf(
				"the rule %s has %d patterns, Claude Approvals allows %d: shorten it by hand",
				strconv.Quote(r.purpose), len(r.paths), maxPatterns))
		}
	}

	return rules, warnings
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
	b.WriteString("#   Do not ask for more people than have write access, or nothing can merge.\n")
	b.WriteString("# - Only \"risk\" is exported. Other dimensions have no counterpart.\n")
	if opt.CodeReview {
		b.WriteString("# - Every rule names claude/code_review, so Claude's Code Review runs on\n")
		b.WriteString("#   every pull request. These reviews are billed, also while the file observes.\n")
	} else {
		b.WriteString("# - No rule names claude/code_review. Once a policy file exists, Code Review\n")
		b.WriteString("#   starts by itself only where a rule names it. Run the exporter with\n")
		b.WriteString("#   --code-review to add it to every rule (these reviews are billed).\n")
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
				quoted[i] = strconv.Quote(p)
			}
			fmt.Fprintf(&b, "    paths: [%s]\n", strings.Join(quoted, ", "))
		} else {
			b.WriteString("    paths:\n")
			for _, p := range r.paths {
				fmt.Fprintf(&b, "      - %s\n", strconv.Quote(p))
			}
		}
		fmt.Fprintf(&b, "    verdict: %s\n", r.verdict)
		if opt.CodeReview {
			b.WriteString("    advisory: [\"claude/code_review\"]\n")
		}
	}
	return b.String()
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
