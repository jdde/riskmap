# AGENTS.md

Orientation for agents and people who work in this repository.

## What Riskmap is

Riskmap is meant to become an open, tool-neutral format (`.riskmap.yml`) with which a repository classifies its files by risk, using globs. Tools derive from it how thoroughly a change is checked: PR briefing, review depth, merge gate.

The format only classifies. What follows from the labels is decided by the tool that reads the result. Who reviews is not part of the format in v1.

## State

The repository holds the specification (Draft 0.3), the CLI in Go, a GitHub Action, pre-commit hooks, example projects with expected results, a language-neutral conformance suite and the survey of prior art. The CLI can validate rule files and hold them against the file tree (`riskmap validate`), classify a change (`riskmap classify`) and gate on it (`riskmap check`), with partial configs in subdirectories. Every command prints JSON by default and a report for people with `--format text`. Open: a backtest; see "Implementing the CLI".

Everything in the repository is written in English: documents, code, comments, error messages.

## Files

| File | Content | Role |
|---|---|---|
| `README.md` | what Riskmap is, quick start, rule basics, commands | entry point for users, not normative |
| `SPEC.md` | specification v1, draft 0.3 | normative |
| `docs/prior-art.md` | inventory of all surveyed implementations, findings in sections F and G | research |
| `docs/demo.gif`, `docs/demo/` | the animation in the README and the scripts that re-create it | `sh docs/demo/record.sh` |
| `go.mod`, `go.sum`, `cmd/`, `internal/` | Go source of the CLI and of the exporter `riskmap-to-claude-approvals` | implementation |
| `.github/workflows/ci.yml` | on every pull request and on pushes to `main` and `develop`: format, `go vet`, tests on Linux, macOS and Windows, coverage check, trial build of every command for six targets, `actionlint` and shellcheck on the workflows and `action.yml`, and on pull requests a run of `action.yml` | CI |
| `.github/workflows/gitflow.yml` | checks source and target branch of a pull request | CI |
| `.github/workflows/release-prepare.yml` | started by hand by the owner: creates `release/<version>` from `develop` and the pull request into `main` | release, see `CONTRIBUTING.md` |
| `.github/workflows/release-publish.yml` | when a `release/*` or `hotfix/*` pull request is merged into `main`: tag, both commands for six targets, checksums, provenance attestation, GitHub release, pull request back into `develop` | release |
| `action.yml` | the GitHub Action: downloads the release binary the action is pinned to, checks it against `checksums.txt`, runs `riskmap check --base`; `version: source` builds from the checkout instead | distribution |
| `.pre-commit-hooks.yaml` | hooks for the pre-commit framework: `riskmap-validate`, `riskmap-classify`, `riskmap-check` | distribution |
| `CONTRIBUTING.md` | branch model (gitflow) and the checks on a pull request | read before opening a pull request |
| `scripts/coverage.sh` | measures test coverage, fails below 99 % | see "Test coverage" |
| `schema/` | JSON Schemas of the output of `classify`, `check` and `validate` | contract for tools that read the output |
| `conformance/` | language-neutral cases for section 12 of the spec, with format and comparison rule in its README | conformance suite |
| `tests/conformance_test.go` | Go runner for `conformance/cases/*.yml` | runs with `go test ./...` |
| `tests/examples/<example>/` | example projects (Next.js, Laravel, Flutter), each with a `.riskmap.yml` | illustration and test basis |
| `tests/acceptance/` | expected results per example and one `.patch` file per case | acceptance test of the CLI |
| `tests/acceptance_test.go` | Go test that runs the cases | runs with `go test ./...` |
| `tests/make-patches.py` | regenerates the patches | see `tests/README.md` |
| `tests/README.md` | format of the cases, comparison rule, maintenance | read first before changing anything under `tests/` |

Reading order to get started: README, then the spec, then sections F and G of the inventory.

Removed on 2026-11-23, before the public history of this repository begins: the German originals, the format sketch `riskmap-formatskizze.md` (its content went into the README) and the per-project profiles `riskmap-steckbriefe/` with `path:line` evidence for the inventory. Earlier versions of this file named commit `bb5d6a8` as their location; that commit is not in the history (it starts with `2cdd799`). Only the maintainer has them.

## Conventions

- **IDs:** `A1`–`A14` are reusable tools and actions, `B1`–`B40` in-repo implementations, `C` products, `D` documented pitfalls. A reference such as "(B13)" in the spec points to the row with that ID in `docs/prior-art.md`.
- **Normative words:** MUST, MUST NOT, SHOULD and MAY are normative in the spec.
- **Section numbers of the spec** are cited in code comments and other documents. When rearranging, update the references.
- **Evidence:** A statement about someone else's implementation needs a source. Where the documentation and the code of an implementation disagree, the code counts.
- **README examples show real output.** When the output of the CLI changes, update the README and re-create the GIF.

## Branches

The repository follows gitflow; `CONTRIBUTING.md` has the details. Work on `feature/<name>` branches created from `develop` and open pull requests into `develop`. Only `release/*` and `hotfix/*` go into `main`. Never commit to `main` or `develop` directly.

## Acceptance tests

`tests/` holds three example projects and their expected classifications. The rule behind it: as long as the `.riskmap.yml` of an example does not change in substance, the result stays the same, whatever changes in the CLI or the spec.

The expected values were derived by hand from draft 0.2 of the spec. `tests/acceptance_test.go` runs them: every file on its own, every change, and for each patch the check that it names exactly the listed paths.

## Test coverage

`sh scripts/coverage.sh` measures the share of statements in `cmd/` and `internal/` that the tests execute and fails below 99 %. CI runs it on every push and pull request and writes the report to the summary of the run. As of 2026-12-12 the value is 99.6 %.

- New code needs tests in the same change; otherwise the check fails.
- The few uncovered statements are listed by the script. They are `main` (it only calls `os.Exit`) and defensive branches that cannot be reached from outside. Do not add such branches lightly: each one eats into the 1 % margin.
- Do not lower the minimum to get a change through. Raise it when the value allows.

## Implementing the CLI

As of 2026-12-12. Steps 1 to 7 of the order below are done, as are partial configs, the checks against the file tree and the conformance suite; v0.2.0 (2026-11-26) was the first release built by the workflows. Open: a backtest (see "Feature ideas").

Go module: `github.com/jdde/riskmap`. Tests run with `go test ./...`.

### Decided

- **Language: Go.** Distribution was decisive: one statically linked binary without a runtime, built for all platforms from one CI job.
- **Built and published in GitHub Actions.** The binaries are attached to GitHub Releases.
- **Where it runs:** locally, in CI and in pre-commit hooks.

Dart was the alternative and was compared with Go in a throwaway experiment (Go 1.27.4, Dart 3.8.2, the same checks). Both passed all checks. In favour of Go:

| Point | Go | Dart |
|---|---|---|
| Targets from one machine | macOS, Linux, Windows, each x64 and arm64 | Linux only, otherwise one runner per operating system |
| Linux binary | static, also runs in Alpine | needs glibc, separate builds for Alpine |
| Detecting anchors, aliases, tags in YAML | public interface | only an internal interface of `package:yaml` |
| Size, whole run | about 3.3 MB, 12 ms | about 6.5 MB, 20 ms |

The maintainer has not worked with Go before (background: JS/TS, PHP, Dart). Keep the code plain and comment Go peculiarities ("Go note: …").

### Technical decisions from the experiment

- **Own glob matcher on bytes**, no library. The spec is the truth about the dialect, and it compares paths as UTF-8 byte sequences.
- **YAML with `go.yaml.in/yaml/v3` through the node tree** (`yaml.Node`), not by decoding into structs. Only the node tree shows anchors, aliases, tags and the position of every value.
- **The library does not check four things by itself**, so they are in our code: anchors, aliases, explicit tags (`TaggedStyle`) and duplicate keys.
- **Numbers are evaluated by our code according to YAML 1.2.** The library reads `012` as 10 and `1_000` as 1000. In YAML 1.2, `012` is the number 12 and `1_000` is text.
- **Git as a subprocess with `-z`**, no git library. Output is read as bytes.
- **`CGO_ENABLED=0`**, so the binaries stay static.
- **Few dependencies.** So far only the YAML library.

### Layout

```
go.mod
cmd/riskmap/        entry point of the CLI: arguments, exit codes, output
cmd/riskmap-to-claude-approvals/   entry point of the exporter (beta), see "Exporters to formats above Riskmap"
internal/glob/      glob dialect from section 3 of the spec
internal/config/    read and validate the rule files, root and partial (sections 2, 4 and 9); yaml.go wraps everything about YAML
internal/eval/      evaluation, merging, special cases, self-protection (sections 5 and 7); tree.go the checks against the file tree (section 4)
internal/result/    result format as JSON (section 6)
internal/input/     sets of paths from a patch and from git (section 10.2); tree.go rule files and file trees from a directory or a commit
internal/export/claudeapprovals/   translation of a rule file into a policy for Claude Approvals
conformance/        language-neutral cases for section 12 of the spec
tests/              example projects, acceptance cases and the Go runners for both
```

Dependencies run in one direction: `cmd` → `result`, `input`, `export` → `eval` → `config` → `glob`. `input` also uses `config` to recognise rule files.

### Commands

`riskmap help` shows the full description.

| Command | Purpose |
|---|---|
| `riskmap classify SOURCE` | Classify a change and print the JSON result of section 6. |
| `riskmap check [--fail-on LEVEL] SOURCE` | Same input and same JSON as `classify`, plus a `check` object with the verdict, and exit code 3 if the risk reaches `LEVEL` (default `high`). An incomplete input always fails. |
| `riskmap validate [--strict] [--notes]` | Check the rule files, run their `tests` blocks and hold the rules against the file tree (spec §4 and §8). That is why there is no separate `riskmap test`. Its JSON has `rules`, `tests`, `findings`, `tree` and the statuses `tests-failed` and `findings-failed`. With `--strict` a glob that matches no file is an error. The report lists errors and warnings and only counts notes; `--notes` lists them too. |
| `riskmap backtest` | later, see feature ideas |

Sources for `classify` and `check`, mutually exclusive:

| Source | Rule file |
|---|---|
| `--base REF [--head REF]` | from the merge base (spec §10.1); `policy.ref` names it |
| `--staged` | from `HEAD`; for pre-commit hooks |
| `--patch FILE` | from the working directory |
| `PATH...` or NUL-separated paths on stdin | from the working directory |

`--root DIR` names the directory of the rule file, `--incomplete` marks the set of paths as incomplete. Options come before the paths; an option after a path is a usage error, because Go's flag package would otherwise read it as a path. `--` ends the options.

### Output for other programs

The output is the basis for other people's tooling, so its shape is a contract (decided 2026-11-24):

- **JSON is the default of every command.** `--format text` prints the report for people.
- **Standard output holds exactly one JSON document** for the exit codes 0, 1 and 3, and nothing for exit code 2. Messages for people go to standard error, in both formats.
- **`schema/result.schema.json` and `schema/validate.schema.json` describe the documents.** `cmd/riskmap/machine_test.go` checks the output of every kind of result against them and fails on a field the schema does not name. When you add or change a field, change the schema, the README section "Building on the output" and the tests in the same change.
- **Fields are only added, never renamed or removed,** while `"riskmap": 1` stays.

Exit codes: `0` a result with `ok` or `incomplete` (classify), below the limit (check), a valid rule file (validate, warnings and notes included); `1` rule file missing or invalid, a test fails, or a finding at the level `error` (`classify` still prints JSON with `no-config` or `invalid-config`); `2` wrong usage, unreadable input or a git error, then without JSON; `3` `check` reached `--fail-on`.

`check` is a convenience on top of the format, not part of the spec: the spec leaves gates to tools, and `check` is the smallest such tool. The same goes for its `check` object in the JSON and for the whole output of `validate`.

### Order

1. Glob matcher with the cases from section 12 of the spec as table tests. **Done.**
2. Read and validate the rule file, with error messages including file and position. **Done.**
3. Evaluation and result format. **Done.**
4. Inputs: paths from stdin, patch file, git refs. **Done.**
5. Acceptance run as a Go test that reads `tests/acceptance/*.yml` and runs in CI. **Done.**
6. Release workflow in GitHub Actions: six targets, checksums, provenance attestation (`actions/attest-build-provenance`, from the next release on). **Done.** The workflow sets the version that `riskmap version` prints; a binary built any other way prints `dev`. The binaries of v0.2.0 still print `dev` and are stamped as built from a modified tree, because that build created its archive folders inside the checkout.
7. Distribution: GitHub Action (`action.yml`) and pre-commit hooks (`.pre-commit-hooks.yaml`). **Done** (2026-12-12). The README shows both with `v0.3.0`, the first release that will have them; adjust it if the next release gets another number. An install script and an npm package were decided against for now (2026-12-12).

Done after that:

- **Partial configs (section 9),** with open question 1 decided as in the draft (2026-12-12). `config.Load` reads the root file and every partial config; `input.RuleFilesInDir` finds them in a working directory (through git if it is a work tree), `Git.RuleFiles` in a commit. A repository whose examples or fixtures contain their own `.riskmap.yml` (like this one under `tests/examples/`) cannot have a root rule file without those becoming partial configs.
- **Checks against the file tree (section 4)** in `internal/eval/tree.go`: `unmatched-glob`, `ineffective-except`, `covered-rule`, `mild-default`. The tree is `input.WorkingTree`: tracked plus untracked, not ignored files in a git work tree, otherwise every file below the directory.
- **`ineffective-except` is a note, not a warning** (decided 2026-12-13). Rule files often give every project rule the same standard exclusions (`**/__tests__/**`, `**/*.spec.tsx` and so on), which have to stay so that a future test file does not count as application code. Most of them take no file out today, and such an exception changes no result. As warnings they buried the few findings that matter. The text report only counts notes; `--notes` lists them.
- **Conformance suite (section 12)** in `conformance/`. The expectations were derived by hand from the spec; all of them passed the CLI on the first run.

### Still to clarify

- **May `default` be lower than the strictest level?** Draft 0.3 proposes: valid, but SHOULD be the strictest, and `validate` warns (`mild-default`). Open until the review of the draft.
- **Windows:** the tests run in CI on `windows-latest` from 2026-12-12 on. The first run on a pull request will tell whether they all pass there; locally only the Windows build of the tests was checked.

Checked on 2026-12-12: the pre-commit framework (4.7.0) builds the hooks with `language: golang` without further ado, with `go install ./...` at the given `rev`.

## Core decisions of the spec

Anyone who changes the spec should know these points. The reasons are in section F of the inventory.

- **Merging instead of first match:** all matching rules count, per dimension the strictest value wins. The order of the rules has no meaning.
- **Monotonicity:** an additional rule can only make things stricter. Self-protection and partial configs rely on this.
- **Fail closed:** unmatched paths get `default`. Incomplete input gives the strictest result. A missing or invalid rule file gives no result, and tools must treat that like the strictest level.
- **Self-protection:** every `.riskmap.yml` is fixed at the strictest level. A change is judged by the rules of the base, never of the head.
- **Typed dimensions:** `risk` (`low`, `medium`, `high`) is predefined. Further dimensions are `ordered`, `set` or `flag`. The name `review` is reserved for a follow-up version.
- **Small glob dialect:** `*` stays in the segment, `**` only as a whole segment, patterns are anchored, no negation, exceptions via `except`.
- **The trace is mandatory:** the JSON result names rule, glob and `reason` and is deterministic.

## Known gaps and inconsistencies

Found on 2026-11-21 when comparing the spec with the research, resolved on 2026-12-12:

- **Reliability of the research:** blocks C and D of the inventory were checked against their primary sources and corrected (D8 had a wrong source, C1, C3, C7, C9 and C11 wrong statements); block E was brought in line. A14 and B31 are still not accessible. The spec and the README now say "53 listed, 51 read".
- **Spec §7:** "only four" implementations with hard-wired self-protection is now eight (A2, A6, A13, B1, B2, B3, B34, B39).
- **Spec §5.1 and inventory G:** B32 no longer counts under "an empty list gives the lowest level"; the count is eleven.
- **Default:** see "Still to clarify".
- **Inventory A:** the number A10 is not assigned; the header says so.
- **Spec §10.2, patch as input:** Draft 0.3 requires decoding git's quoting when a tool reads a patch.

The places the draft left open and the CLI had decided provisionally (labels without a value, the top-level `because`, the order of the trace, `policy.ref`, `dimensions`, `path_base64`, typing of YAML values, `x-*`, duplicate globs, empty lists, set values of self-protection, renames and copies, the spelling of a path, and the three points of the glob dialect) are written into Draft 0.3, listed in its appendix A. They count as proposals until the review of the draft accepts them. The nine open questions of the spec are in its section 13, each with a proposal.

## Feature ideas

Ideas that are not in the spec yet. Append new ideas here, with date and occasion.

### Backtest against old pull requests

Added 2026-11-21. Related to open question 8 of the spec.

**Idea:** a command evaluates a `.riskmap.yml` against the last N pull requests of a repository. An agent can run it while configuring and sees how the current configuration would have acted on these PRs before it is switched on.

**Occasion:** the most common reason why risk levels were rolled back or rejected in the surveyed projects was a badly calibrated list:

- B36 shortened its list because directory patterns made almost every PR risky.
- In B8, 52.7 % of new PRs were `risk:high`.
- B14 rejected levels because only about 7 % of the last 40 PRs would have been routed differently.
- B30 uses old PRs with a known target level as a regression test, B5 has a backtest script for its thresholds.

With `default: high` this hits Riskmap in particular: every path without a rule is high.

**Sketch** (a proposal, nothing is decided):

- Input: a rule file and a set of old PRs, each as a list of paths. Old and new paths of renames and deleted files count as in section 10.2 of the spec.
- The backtest judges all PRs with the rule file under test. That deliberately deviates from section 10.1, which requires the rules of the base in operation.
- Output as JSON, so an agent can evaluate it:
  - Distribution of the PRs per value of each dimension, for example the share of `risk: high`.
  - Share of PRs whose result comes only from `default`. That shows missing rules.
  - Per rule: how many PRs it matched and how often it determined the result. Rules without matches and rules that match almost everything stand out this way.
  - The PRs per level with their trace, as a sample to read.
- Comparison of two rule files: which PRs would be classified differently. That makes a rule change reviewable and answers B14's question of how many PRs would be routed differently at all.
- Read-only. The backtest sets no labels and no status.

**Open:**

- Does the command belong to the reference tool or is it a separate tool? The CLI plan lists it as `riskmap backtest` for now. Draft 0.3 proposes for open question 8 that a backtest is a concern of tools, so either is possible.
- Where do the path lists come from: the local git history of merge commits or the API of the host? The local variant needs no token but sees squash merges only as one commit.
- Should the spec standardise the output format of the backtest, or is the result format of section 6 per PR enough?
- Are there warning thresholds, such as "more than X % of PRs are `high`", or does the judgement stay with the agent?

### Exporters to formats above Riskmap

Added 2026-12-07. Occasion: Anthropic released Claude Approvals (public beta, announced 2026-11-23), whose policy file `.claude/approvals.yml` resembles a `.riskmap.yml`. The README section "Riskmap and Claude Approvals" explains the difference to users.

**Idea:** an exporter writes the file of a tool that decides (who approves, what blocks) from a `.riskmap.yml` and a mapping from each level to that tool's terms. The first one targets Claude Approvals.

**State:** a beta exists since 2026-12-07 as `cmd/riskmap-to-claude-approvals`, with the translation in `internal/export/claudeapprovals`. It prints the policy to standard output and warnings to standard error. Its output is a starting point for editing by hand. It stays a beta because no generated file has been loaded by Claude Approvals itself yet, which needs a Claude Team or Enterprise plan. From the next release on it is in the release archives next to `riskmap`.

**How it translates:**

- Every rule with a `risk` becomes one rule: `match` and `except` become `paths` with `"!"` items, `reason` and `id` become the `purpose`, the level becomes a verdict (default `low=approves:1`, `medium=comments:2`, `high=comments:3`, changed with `--verdict`).
- `default` becomes a rule on `"**"` that leaves out the globs of all other rules. A plain `"**"` would put the default on top of every rule, because every matching rule counts.
- A path that `except` takes out of a rule is left out of the default rule too. A further rule gives such paths the default unless a rule without `except` covers them. It can ask for too much, never for too little.
- The rule file itself gets the verdict of the strictest level (self-protection).
- The file is written with `mode: observe` unless `--enforce` is given, and names `claude/code_review` only with `--code-review`, because those reviews are billed.
- The mapping, `enforce` and `code-review` can live under `x-claude-approvals` in the root `.riskmap.yml`; flags override them for one run.
- Rules of partial configs become rules of the root policy with their directory in front of each glob; a directory name with `[`, `{` or `}` is escaped, one with `*`, `?` or a backslash is an error.
- In Claude Approvals `dir/**` also matches the path `dir` itself (a symlink or a submodule); in Riskmap it does not. For a literal folder the exporter adds `"!dir"` and a rule for the folder where Riskmap gives it the default, unless the rule already has the level of the default, and a rule per level for folders that an exception names. For folders with a wildcard it can ask for too much, never for too little.
- It warns at the limits of the format (256 patterns per rule, 1,024 list entries, 512 rules, 1,000 characters of purpose, 448 KiB per file).
- `--check FILE` exits with 3 if the file differs from what the rule file gives today, for CI.
- `TestSameResultAsRiskmap` checks for all files of the three example projects, and for the folders their globs name, that the generated rules ask exactly what the risk level maps to. It uses our own glob matcher in place of theirs, with the `dir/**` difference emulated.

**Decided:**

- **Name: `riskmap-to-claude-approvals`.** An exporter to a proprietary format carries the product in its name. Further exporters follow the pattern `riskmap-to-<target>`.
- **It lives in this repository, beside the CLI,** not in the format and not as a command of `riskmap`. The spec stays tool-neutral.

**Findings from the documentation of Claude Approvals** (read 2026-12-07: `code.claude.com/docs/en/approvals`, `approvals-policy`, `approvals-classifiers`; on 2026-12-12 also the `claude-approvals` skill bundled with Claude Code 2.1.345, `references/explain.md`; not checked against behaviour):

- Same as Riskmap: every matching rule counts and the strictest verdict wins; the rules of the default branch judge a pull request; policy files are protected.
- A rule-by-rule translation keeps the result as long as a higher level never maps to a milder verdict.
- A changed file that no rule covers gets no requirement. The exporter must always write a rule on `"**"` from `default`.
- A policy file in a subdirectory replaces the root's rules there instead of adding to them. That contradicts monotonicity, so the exporter writes only the root file.
- The glob dialect is wider (`{a,b}`, `[ab]`, `"!"` items). `*` stays in one folder and `**` must be a whole segment, as in section 3 of the spec. A pattern without `/` and `**` only matches in the folder of the policy file, as in Riskmap. `except` becomes `"!"` items. A literal `[` is written `[[]`, a brace with a backslash in single quotes, a leading `@` or `!` with a backslash. `dir/**` also matches `dir` itself.
- A condition cannot read CI results, so the output of `riskmap check` cannot feed a policy at run time. Generating the file is the only deterministic link.

**Decided on 2026-12-12:** the mapping lives under `x-claude-approvals` in the `.riskmap.yml`; the release workflow builds the exporter; `set` and `flag` dimensions are not exported, with a warning; `--check` covers a stale file. The glob question is answered from the skill's reference: the anchoring agrees, and the one difference (`dir/**` and `dir`) is handled.

**Open:**

- Load a generated file into Claude Approvals once, in a repository with a Team or Enterprise plan. Then the beta label can go.
- Claude Approvals is a beta; its format can change.
