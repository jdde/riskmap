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
	"path/filepath"

	"github.com/jdde/riskmap/internal/config"
	"github.com/jdde/riskmap/internal/export/claudeapprovals"
)

// version is replaced at build time, as in cmd/riskmap.
var version = "dev"

// Exit codes, the same as those of riskmap.
const (
	exitOK      = 0 // the policy was written
	exitInvalid = 1 // no rule file or an invalid one
	exitUsage   = 2 // wrong arguments or a file could not be read
)

const usage = `riskmap-to-claude-approvals (beta) writes a policy file for Claude Approvals
from a .riskmap.yml. The result is a starting point to edit by hand.

Usage:
  riskmap-to-claude-approvals [OPTIONS] > .claude/approvals.yml

The policy goes to standard output, warnings go to standard error.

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
  --version
      Print the version.

Exit codes:
  0  the policy was written
  1  the .riskmap.yml is missing or invalid
  2  wrong usage or a file could not be read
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

	file := filepath.Join(*root, config.FileName)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(stderr, "%s: no %s in %s\n", name, config.FileName, *root)
		return exitInvalid
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return exitUsage
	}
	cfg, err := config.Parse(config.FileName, data)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitInvalid
	}

	policy, warnings := claudeapprovals.Generate(cfg, claudeapprovals.Options{
		Verdicts:   verdicts,
		Enforce:    *enforce,
		CodeReview: *codeReview,
	})
	for _, w := range warnings {
		fmt.Fprintf(stderr, "%s: warning: %s\n", name, w)
	}
	fmt.Fprint(stdout, policy)
	return exitOK
}
