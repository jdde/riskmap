// Command riskmap-to-claude-approvals writes a policy file for Claude
// Approvals from a .riskmap.yml.
//
// It is an exporter: a tool on the layer above Riskmap. The name carries the
// product because the target format is proprietary. Beta.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/jdde/riskmap/internal/config"
	"github.com/jdde/riskmap/internal/export/claudeapprovals"
	"github.com/jdde/riskmap/internal/input"
)

// version is replaced at build time, as in cmd/riskmap.
var version = "dev"

// Exit codes, the same as those of riskmap.
const (
	exitOK      = 0 // the policy was written, or --check found it up to date
	exitInvalid = 1 // no rule file or an invalid one
	exitUsage   = 2 // wrong arguments or a file could not be read
	exitStale   = 3 // --check: the policy file differs from what would be written
)

const usage = `riskmap-to-claude-approvals (beta) writes a policy file for Claude Approvals
from a .riskmap.yml. The result is a starting point to edit by hand.

Usage:
  riskmap-to-claude-approvals [OPTIONS] > .claude/approvals.yml
  riskmap-to-claude-approvals [OPTIONS] --check .claude/approvals.yml

The policy goes to standard output, warnings go to standard error. Rules of
partial configs (a .riskmap.yml in a subdirectory) become rules of the one
policy file in the root.

Options:
  --root DIR
      Directory that holds the .riskmap.yml. Default: the current directory.
  --verdict LEVEL=CLAUDE:SEATS
      What a risk level asks for. May be given once per level.
      CLAUDE is "approves" (Claude may approve) or "comments" (Claude never
      approves). SEATS is the number of people who must approve; the author
      counts, so 2 is the author and one more person. LEVEL=blocks lets
      nothing at that level merge.
      Default: low=approves:1 medium=comments:2 high=comments:3
  --enforce
      Leave out "mode: observe". The policy then decides as soon as it is on
      the default branch.
  --code-review
      Name Claude's Code Review on every rule. These reviews are billed.
  --check FILE
      Write nothing. Compare FILE with the policy that would be written, and
      exit with 3 if they differ. For CI, when the file is not edited by hand.
  --version
      Print the version.

The same settings can live in the .riskmap.yml, where the rule file's own
protection covers them. Options on the command line win over them:

  x-claude-approvals:
    verdicts: { low: "approves:1", medium: "comments:2", high: "comments:3" }
    enforce: false
    code-review: false

Exit codes:
  0  the policy was written, or --check found FILE up to date
  1  the .riskmap.yml is missing or invalid, or cannot be translated
  2  wrong usage or a file could not be read
  3  --check: FILE is missing or differs
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	const name = "riskmap-to-claude-approvals"
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage) }
	root := flags.String("root", ".", "")
	enforce := flags.Bool("enforce", false, "")
	codeReview := flags.Bool("code-review", false, "")
	showVersion := flags.Bool("version", false, "")
	check := flags.String("check", "", "")
	verdicts := map[string]claudeapprovals.Verdict{}
	// Go note: flags.Func calls the function for every --verdict on the
	// command line, so the option can be repeated.
	flags.Func("verdict", "", func(value string) error {
		level, verdict, err := claudeapprovals.ParseVerdict(value)
		if err != nil {
			return err
		}
		verdicts[level] = verdict
		return nil
	})

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "%s: unexpected argument %q\n", name, flags.Arg(0))
		return exitUsage
	}
	if *showVersion {
		fmt.Fprintln(stdout, name, version)
		return exitOK
	}

	files, err := input.RuleFilesInDir(*root)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return exitUsage
	}
	if files == nil {
		fmt.Fprintf(stderr, "%s: no %s in %s\n", name, config.FileName, *root)
		return exitInvalid
	}
	cfg, err := config.Load(files)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitInvalid
	}

	// The settings in the rule file, then the options given on the command
	// line on top.
	opt, err := claudeapprovals.Settings(cfg)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitInvalid
	}
	if opt.Verdicts == nil {
		opt.Verdicts = map[string]claudeapprovals.Verdict{}
	}
	for level, v := range verdicts {
		opt.Verdicts[level] = v
	}
	// Go note: Visit calls the function only for the options that were given.
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "enforce":
			opt.Enforce = *enforce
		case "code-review":
			opt.CodeReview = *codeReview
		}
	})

	policy, warnings, err := claudeapprovals.Generate(cfg, opt)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return exitInvalid
	}
	for _, w := range warnings {
		fmt.Fprintf(stderr, "%s: warning: %s\n", name, w)
	}
	if *check == "" {
		fmt.Fprint(stdout, policy)
		return exitOK
	}

	current, err := os.ReadFile(*check)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		fmt.Fprintf(stderr, "%s: %s does not exist; write it with: %s > %s\n", name, *check, name, *check)
		return exitStale
	case err != nil:
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return exitUsage
	case string(current) != policy:
		fmt.Fprintf(stderr, "%s: %s is out of date with %s; write it again with: %s > %s\n", name, *check, config.FileName, name, *check)
		return exitStale
	}
	fmt.Fprintf(stderr, "%s: %s is up to date\n", name, *check)
	return exitOK
}
