package eval

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/jdde/riskmap/internal/config"
	"github.com/jdde/riskmap/internal/glob"
)

// This file holds the checks of section 4 of SPEC.md that go beyond the rule
// file itself: what the rules do to the files of a repository. They do not
// make a rule file invalid. They point at rules that probably do not do what
// their author meant.

// Levels of a finding.
const (
	LevelError   = "error"   // fails "riskmap validate"
	LevelWarning = "warning" // probably a mistake
	LevelNote    = "note"    // worth a look; changes no result today
)

// Checks that a finding can come from.
const (
	CheckUnmatchedGlob     = "unmatched-glob"     // a glob of "match" matches no file
	CheckIneffectiveExcept = "ineffective-except" // a glob of "except" takes no file out
	CheckCoveredRule       = "covered-rule"       // the rule never changes a result
	CheckMildDefault       = "mild-default"       // the default is not the strictest risk
)

// Finding is one result of the checks.
type Finding struct {
	Level   string
	Check   string
	File    string // the rule file
	Line    int    // 0 if the finding has no position
	Column  int
	Rule    string // the rule id, if the finding is about a rule
	Glob    string // the glob, if the finding is about one
	Message string
}

// CheckFile runs the checks that need no file tree.
func CheckFile(cfg *config.Config) []Finding {
	var findings []Finding
	risk, _ := cfg.Dimension("risk") // always declared
	level := cfg.Default["risk"].Level
	if strictest := risk.Values[len(risk.Values)-1]; level != strictest {
		findings = append(findings, Finding{
			Level: LevelWarning, Check: CheckMildDefault, File: cfg.File,
			Message: fmt.Sprintf("the default is risk %q: a path that no rule names, such as a new kind of file, counts as less than %q", level, strictest),
		})
	}
	return findings
}

// CheckTree runs the checks against the files of a repository. files are
// paths relative to the root, written with "/". With strict, a glob that
// matches no file is an error instead of a warning.
//
// The findings come in the order of the rules, root file first.
func CheckTree(cfg *config.Config, files [][]byte, strict bool) []Finding {
	type usage struct {
		matched  map[string]bool // globs of "match" that matched a file
		excepted map[string]bool // globs of "except" that took a file out
		applies  int             // files the rule applies to
		decides  bool            // whether the rule changes the result of a file
	}
	uses := make([]usage, len(cfg.Rules))
	for i := range uses {
		uses[i] = usage{matched: map[string]bool{}, excepted: map[string]bool{}}
	}

	for _, file := range files {
		var applying []int
		for i, rule := range cfg.Rules {
			path, inside := Relative(file, rule.Dir)
			if !inside {
				continue
			}
			matched := false
			for _, g := range rule.Match {
				if g.Match(path) {
					uses[i].matched[g.String()] = true
					matched = true
				}
			}
			if !matched {
				continue
			}
			excepted := false
			for _, g := range rule.Except {
				if g.Match(path) {
					uses[i].excepted[g.String()] = true
					excepted = true
				}
			}
			if !excepted {
				applying = append(applying, i)
			}
		}
		// A rule changes the result of a file unless the other rules that
		// apply to it give the same labels or stricter ones.
		for _, i := range applying {
			uses[i].applies++
			others := config.Labels{}
			for _, j := range applying {
				if j != i {
					merge(cfg, others, cfg.Rules[j].Labels)
				}
			}
			if len(applying) == 1 || !covers(cfg, others, cfg.Rules[i].Labels) {
				uses[i].decides = true
			}
		}
	}

	var findings []Finding
	level := LevelWarning
	if strict {
		level = LevelError
	}
	for i, rule := range cfg.Rules {
		u := uses[i]
		for _, g := range rule.Match {
			if u.matched[g.String()] {
				continue
			}
			message := fmt.Sprintf("glob %q of rule %q matches no file", g.String(), rule.ID)
			if rule.Dir != "" {
				message += " below " + rule.Dir + "/"
			}
			if example := matchIgnoringCase(g, rule.Dir, files); example != nil {
				message += fmt.Sprintf("; it would match %q if case were ignored, and case counts", example)
			}
			findings = append(findings, finding(rule, g.String(), level, CheckUnmatchedGlob, message))
		}
		// An exception that takes no file out is only a note: it is often
		// written ahead of time, for files that do not exist yet, such as a
		// test next to a source file. Today the rule gives the same result
		// with it as without it.
		for _, g := range rule.Except {
			if !u.excepted[g.String()] {
				findings = append(findings, finding(rule, g.String(), LevelNote, CheckIneffectiveExcept,
					fmt.Sprintf("exception %q of rule %q takes no file out of the rule", g.String(), rule.ID)))
			}
		}
		if u.applies > 0 && !u.decides {
			findings = append(findings, finding(rule, "", LevelNote, CheckCoveredRule,
				fmt.Sprintf("rule %q changes no result: every file it applies to gets the same labels or stricter ones from other rules", rule.ID)))
		}
	}
	return findings
}

// finding fills in where a finding about a rule, or about one of its globs,
// is written.
func finding(rule config.Rule, g, level, check, message string) Finding {
	f := Finding{Level: level, Check: check, File: rule.File, Line: rule.Line, Rule: rule.ID, Glob: g, Message: message}
	if pos, present := rule.Positions[g]; present {
		f.Line, f.Column = pos.Line, pos.Column
	}
	return f
}

// covers reports whether the labels in "have" are at least as strict as
// those in "want", in every dimension that "want" names.
func covers(cfg *config.Config, have, want config.Labels) bool {
	for _, d := range cfg.Dimensions {
		w, named := want[d.Name]
		if !named {
			continue
		}
		h := have[d.Name]
		switch d.Kind {
		case config.Ordered:
			if d.Rank(h.Level) < d.Rank(w.Level) {
				return false
			}
		case config.Set:
			if len(union(h.Set, w.Set)) != len(union(h.Set, nil)) {
				return false
			}
		case config.Flag:
			if w.Flag && !h.Flag {
				return false
			}
		}
	}
	return true
}

// matchIgnoringCase returns a file below dir that the glob matches if case is
// ignored, or nil. On macOS and Windows such a file can be the one the glob
// was meant for (open question 6 of the spec).
func matchIgnoringCase(g *glob.Pattern, dir string, files [][]byte) []byte {
	// Lower case keeps a valid glob valid: Unicode maps no character to
	// lower case punctuation, so no "*", "?", "/" or forbidden character
	// appears. The error cannot happen.
	lower, _ := glob.Compile(strings.ToLower(g.String()))
	for _, file := range files {
		if path, inside := Relative(file, dir); inside && lower.Match(bytes.ToLower(path)) {
			return file
		}
	}
	return nil
}
