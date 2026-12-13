# Riskmap

**One small file that tells every tool which parts of your repository are risky to change.**

You write a `.riskmap.yml` that sorts your files into `low`, `medium` and `high` risk. The `riskmap` CLI then looks at a change (a pull request, a commit, a patch) and answers: *how risky is this, and why?* It answers in JSON, so your own scripts, bots and gates can build on it, or as a report for people.

![An editor session: a .riskmap.yml is added, a component change passes, a change to the CI workflow is blocked](docs/demo.gif)

```yaml
# .riskmap.yml
version: 1

default: { risk: high }        # no rule matches? treat it as risky

rules:
  - id: docs
    match: ["docs/**", "README.md"]
    labels: { risk: low }
    reason: "Documentation, no effect at runtime"

  - id: ci
    match: [".github/**"]
    labels: { risk: high }
    reason: "CI and gates must not loosen themselves"
```

```console
$ riskmap check --base main --format text
risk: high

  high    .github/workflows/ci.yml
          ci: CI and gates must not loosen themselves
  low     docs/setup.md
          docs: Documentation, no effect at runtime

riskmap: FAILED: 1 of 2 changed paths at risk "high" or higher (--fail-on high)
```

Why you might want this:

- **Review where it matters.** A typo fix in the docs and a change to the payment flow should not get the same amount of attention. That matters even more when AI agents write more code than people can read in full.
- **One source of truth.** The same file can feed your merge gate, your PR bot and your pre-commit hook. Riskmap only classifies; what happens at each level is up to the tool that reads the result.
- **Safe by default.** Anything you forgot to list gets the `default`. The rule file itself always counts as the highest level, so nobody can quietly lower the bar in the same pull request.

## Quick start

### 1. Install

Riskmap is a single binary without dependencies. Download the archive for your system from the [latest release](https://github.com/jdde/riskmap/releases/latest) (macOS, Linux and Windows, each for x64 and arm64), unpack it and put `riskmap` on your `PATH`. The release lists the SHA-256 of every archive in `checksums.txt`, and from v0.3.0 on each archive carries a signed provenance attestation. To check that an archive was built by this repository's release workflow:

```sh
gh attestation verify riskmap_0.3.0_linux_amd64.tar.gz --repo jdde/riskmap
```

Or build it with Go 1.27 or newer:

```sh
go install github.com/jdde/riskmap/cmd/riskmap@latest
```

### 2. Add a `.riskmap.yml` to the root of your repository

Start from the example closest to your stack and adjust the paths:

| Stack | Rule file | Shows |
|---|---|---|
| Next.js, Prisma, NextAuth, Stripe | [`tests/examples/nextjs-web/.riskmap.yml`](tests/examples/nextjs-web/.riskmap.yml) | `except`, one file matched by two rules |
| Laravel API | [`tests/examples/laravel-api/.riskmap.yml`](tests/examples/laravel-api/.riskmap.yml) | a broad mild rule plus narrow strict rules, a custom ordered dimension |
| Flutter app | [`tests/examples/flutter-app/.riskmap.yml`](tests/examples/flutter-app/.riskmap.yml) | labels beyond risk: `domain` and `platform` |

A good first version has three kinds of rules: what is clearly harmless (docs, tests), what is ordinary (UI, application code) and what must never slip through (auth, payments, migrations, CI). Leave `default` at `high` and let everything else fall into it.

### 3. Check the file

```console
$ riskmap validate --format text
.riskmap.yml is valid: 8 rules, 9 tests passed, 27 files checked
```

Mistakes are reported with their position, all at once:

```
.riskmap.yml:2:17: label "risk": "hihg" is not one of low, medium, high
.riskmap.yml:4:13: invalid glob "src/{a,b}/**": "{" is not allowed
```

`validate` also holds the rules against the files in the directory (in a git repository: the files git tracks, plus new ones that are not ignored). What it finds does not make the file invalid, but points at rules that probably do not do what you meant:

```console
$ riskmap validate --format text
.riskmap.yml:8:13: warning: glob "doc/**" of rule "docs" matches no file
.riskmap.yml is valid: 2 rules, 0 tests passed, 5 files checked, 1 warning
```

| Finding | Level |
|---|---|
| a glob of `match` matches no file; with a hint if it would match when case were ignored | warning, an error with `--strict` |
| a glob of `except` takes no file out of its rule | note |
| the `default` is not `high` | warning |
| a rule changes no result: every file it applies to gets the same labels or stricter ones from other rules | note |

A note changes no result today. An exception written ahead of time, for tests or assets that do not exist yet, is one. The report only counts notes; `--notes` lists them. The JSON always has every finding.

### 4. Use it

Every command prints JSON unless you ask for `--format text`. The GitHub Action and the pre-commit hooks below come with v0.3.0, the first release that has them.

**On your machine**, to see what your branch touches:

```sh
riskmap check --base main --format text
```

**As a pre-commit hook**, with the [pre-commit](https://pre-commit.com) framework. It builds `riskmap` with Go at the tag you name:

```yaml
# .pre-commit-config.yaml
repos:
  - repo: https://github.com/jdde/riskmap
    rev: v0.3.0
    hooks:
      - id: riskmap-validate   # checks .riskmap.yml whenever it changes
      - id: riskmap-check      # stops a commit whose staged files reach "high"
        args: [--fail-on, high]
```

`riskmap-classify` is a third hook that only prints the risk of what is staged. Without the framework, a plain `.git/hooks/pre-commit` does the same:

```sh
#!/bin/sh
riskmap check --staged --fail-on high --format text
```

**In GitHub Actions**, with the action from this repository. It downloads the binary of the release you pin, checks it against `checksums.txt` and runs `riskmap check` on the pull request. The rule file is read from the point where the branch left the base branch, so a pull request cannot relax the rules it is judged by. This needs the full history:

```yaml
on: pull_request
jobs:
  riskmap:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v5
        with:
          fetch-depth: 0
      - uses: jdde/riskmap@v0.3.0
        with:
          fail-on: high          # empty: report only, never fail on a level
```

The step fails at `fail-on` and whenever the rule file is missing or invalid. It writes the report to the summary of the run and sets the outputs `risk`, `status`, `passed` and `result` (the path of the JSON document) for later steps. `root` names another directory for the rule file, `base` and `head` other commits.

**In any other CI**, run the CLI with the base of the change:

```sh
riskmap check --base "origin/$TARGET_BRANCH" --fail-on high --format text
```

**From your own tooling**, see the next section.

## Building on the output

The JSON result is the product; the text report is only a view of it. `riskmap classify` prints the classification, `riskmap check` prints the same document plus a verdict and sets the exit code.

```console
$ riskmap check --base main
```

```json
{
  "riskmap": 1,
  "status": "ok",
  "policy": { "ref": "4f2a…", "files": [{ "path": ".riskmap.yml", "sha256": "9c1e…" }] },
  "dimensions": {
    "risk": { "type": "ordered", "values": ["low", "medium", "high"] }
  },
  "labels": { "risk": "high" },
  "paths": [
    {
      "path": ".github/workflows/ci.yml",
      "labels": { "risk": "high" },
      "because": [
        { "kind": "rule", "config": ".riskmap.yml", "rule": "ci", "glob": ".github/**", "reason": "CI and gates must not loosen themselves" }
      ]
    },
    {
      "path": "docs/setup.md",
      "labels": { "risk": "low" },
      "because": [
        { "kind": "rule", "config": ".riskmap.yml", "rule": "docs", "glob": "docs/**", "reason": "Documentation, no effect at runtime" }
      ]
    }
  ],
  "check": { "fail_on": "high", "passed": false, "failing_paths": 1 }
}
```

What you can rely on:

- **One JSON document on standard output** for the exit codes 0, 1 and 3. Messages for people go to standard error. With exit code 2 (wrong usage, git failed) standard output is empty.
- **The same input gives the same bytes.** Keys have a fixed order, lists are sorted, there is no timestamp.
- **`status` tells you what you got.** `ok` and `incomplete` carry `labels` and `paths`. `no-config` and `invalid-config` carry no labels; treat them like the highest risk. `invalid-config` lists the problems under `errors`, each with `file`, `line`, `column` and `message`.
- **`dimensions` names the levels in order,** mildest first, so you can compare levels without parsing the rule file.
- **`because` explains every path:** the rule, the glob that matched and the `reason` you wrote.
- **`validate` lists its findings** under `findings`, each with `level` (`error`, `warning`, `note`), `check`, `file`, position, `rule`, `glob` and `message`, and the number of files it checked under `tree.files`. Only a finding at the level `error` fails, with the status `findings-failed`; that takes `--strict`.
- **A JSON Schema describes each document:** [`schema/result.schema.json`](schema/result.schema.json) for `classify` and `check`, [`schema/validate.schema.json`](schema/validate.schema.json) for `validate`. The tests of the CLI check its output against them. Later versions may add fields, so ignore the ones you do not know.

A few things to do with it, using [`jq`](https://jqlang.org):

```sh
# The overall risk as a plain word, for a shell script
riskmap classify --base main | jq -r '.labels.risk'

# Every path at "medium" or above, whatever the levels are called
riskmap classify --base main | jq -r '
  .dimensions.risk.values as $levels
  | .paths[]
  | .labels.risk as $risk
  | select(($levels | index($risk)) >= ($levels | index("medium")))
  | .path'

# A Markdown list for a pull request comment
riskmap classify --base main | jq -r '
  .paths[] | "- `\(.path)`: **\(.labels.risk)** (\(.because | map(.reason // .kind) | join("; ")))"'

# Fail closed in your own gate: anything but a clean result counts as high
risk=$(riskmap classify --base main | jq -r 'if .status == "ok" then .labels.risk else "high" end') || risk=high
```

## How rules work

- **All matching rules count, the strictest wins.** There is no "first match", so the order of your rules does not matter. A file matched by a `medium` rule and a `high` rule is `high`.
- **Unmatched paths get `default`.** Keep it at `high`.
- **`except` takes paths out of one rule.** There is no negation with `!`.
- **Renames count twice, deletions count.** Moving a file out of a protected folder is still a change to that folder.
- **Every rule needs a `reason`.** It shows up in the result, so a reviewer sees why a change was flagged.

Globs are deliberately simple:

| Pattern | Matches |
|---|---|
| `README.md` | only the file in the root, not `docs/README.md` |
| `src/*.ts` | `src/a.ts`, not `src/lib/a.ts` (`*` stays inside one directory) |
| `src/**` | everything below `src/` |
| `**/*.test.ts` | every `*.test.ts`, at any depth |
| `docs/**` | does not match `docs2/x.md` (patterns match the whole path) |

Dotfiles are matched like any other file, case matters, and `!`, `{}`, `[]` are not allowed.

### More than risk

`risk` is built in. You can declare labels of your own, and Riskmap merges them over all changed files:

```yaml
dimensions:
  domain:    { type: set }      # values are collected: [auth, payments]
  protected: { type: flag }     # true if any file sets it
  data:      { type: ordered, values: [none, internal, personal] }   # highest wins

rules:
  - id: payments
    match: ["src/lib/stripe.ts", "src/app/api/checkout/**"]
    labels: { risk: high, domain: [payments] }
    reason: "Payment flow"
```

### Rule files in subdirectories

In a monorepo, a project can keep its rules next to its code. A `.riskmap.yml` in a subdirectory adds rules for the paths below it, with globs relative to its own directory:

```yaml
# apps/web/.riskmap.yml
version: 1
rules:
  - id: ui
    match: ["src/components/**"]       # apps/web/src/components/**
    labels: { risk: low }
    reason: "Components of the web app"
```

It may only contain `version`, `rules`, `tests` and keys starting with `x-`; `default` and `dimensions` stay in the root file. Its rules count together with those of the root file, so it can make a path stricter but cannot cancel a root rule. One thing to know: where one of its rules matches, the root `default` no longer applies, just as with a rule in the root file. Every `.riskmap.yml` is itself at the highest level, wherever it lives.

### Tests inside the rule file

Pin down what you expect, so a later edit of the rules cannot change it unnoticed. `riskmap validate` runs them.

```yaml
tests:
  - path: "src/app/api/checkout/route.ts"
    expect: { risk: high, domain: [payments] }
  - path: "docs2/readme.md"          # near miss: not docs/
    expect: { risk: high }
```

## Commands

| Command | Purpose |
|---|---|
| `riskmap classify SOURCE` | Classify a change. Exit code 0 whatever the risk is. |
| `riskmap check [--fail-on LEVEL] SOURCE` | The same result plus a verdict. Exit code 3 if the change is at `LEVEL` (default `high`) or above. |
| `riskmap validate [--strict] [--notes]` | Check the rule files, run their `tests` blocks and hold the rules against the files in the directory. Exit code 1 if a file is invalid, a test fails, or with `--strict` a glob matches no file. `--notes` lists the notes in the report, not only their number. |
| `riskmap help` | Full description of all options. |

All three print JSON by default and a report for people with `--format text`.

`SOURCE` says where the changed paths come from:

| Source | Paths | Rule file read from |
|---|---|---|
| `--base REF [--head REF]` | commits since the branch left `REF` | the branch point |
| `--staged` | what `git commit` would commit | the last commit |
| `--patch FILE` | a patch written by git (`-` for standard input) | the working directory |
| `PATH...` | the given paths | the working directory |
| *(nothing)* | NUL-separated paths from standard input | the working directory |

Options come before the paths: `riskmap check --fail-on medium src/a.ts`. Paths are written the way git writes them, relative and with `/`. A path written another way (`./src/a.ts`, `src/../a.ts`, `/src/a.ts`) is not matched against the rules and counts as the highest level, so that a different spelling cannot slip past a strict rule.

Exit codes: `0` success, `1` the rule file is missing or invalid, `2` wrong usage or a git error, `3` `check` reached the `--fail-on` level. A missing or broken rule file is never a pass.

## Riskmap and Claude Approvals

[Claude Approvals](https://code.claude.com/docs/en/approvals) also puts a YAML file with path globs into your repository, `.claude/approvals.yml`. The two files look alike and answer different questions:

| | Riskmap | Claude Approvals |
|---|---|---|
| Question | How risky is this change, and why? | Who must approve this pull request, and may Claude approve it? |
| A rule gives | labels: `risk` and dimensions of your own | a verdict: what Claude may do and how many people must approve |
| Result | a JSON document that any tool can read | a check, a comment and an approving review on the pull request |
| Runs | wherever git runs: your machine, a pre-commit hook, any CI, any code host | on github.com, for Claude Team and Enterprise plans |
| A file no rule matches | gets `default`, which you keep at `high` | gets no requirement |
| Format | an open specification that any tool can implement | part of one product |

Riskmap stops where Claude Approvals starts. It says what a change is and leaves open what follows from that: who reviews, what blocks, what an agent may merge on its own. Claude Approvals decides exactly that, for one code host and one reviewer product. A pre-commit hook, a GitLab pipeline or a bot of your own needs the classification too and cannot read an approval policy.

So the two stack. The `.riskmap.yml` stays the one place where your repository says which paths are risky, and an approval policy is one of the things derived from it. Both merge rules the same way (every matching rule counts, the strictest wins) and both judge a pull request by the rules of the target branch, so a rule file translates rule by rule.

### Exporter: `riskmap-to-claude-approvals` (beta)

A second command writes a `.claude/approvals.yml` from your `.riskmap.yml`. It carries the product in its name because the target format is proprietary; exporters to other formats can follow the same way. It is in the release archives next to `riskmap`, or:

```sh
go install github.com/jdde/riskmap/cmd/riskmap-to-claude-approvals@latest
riskmap-to-claude-approvals > .claude/approvals.yml
```

For the first example at the top of this page it prints, after a comment block that explains the file:

```yaml
version: 1
mode: observe
rules:
  - purpose: "Documentation, no effect at runtime (risk: low, riskmap rule \"docs\")"
    paths: ["docs/**", "README.md", "!docs"]
    verdict: { claude: approves, seats: 1 }
  - purpose: "CI and gates must not loosen themselves (risk: high, riskmap rule \"ci\")"
    paths: [".github/**"]
    verdict: { claude: comments, seats: 3 }
  - purpose: "Everything no other rule covers (risk: high, riskmap default)"
    paths:
      - "**"
      - "!docs/**"
      - "!README.md"
      - "!.github/**"
    verdict: { claude: comments, seats: 3 }
  - purpose: "A folder that a rule names with \"/**\", for the path of the folder itself, such as a symlink or a submodule (risk: high, riskmap default)"
    paths: ["docs"]
    verdict: { claude: comments, seats: 3 }
  - purpose: "The Riskmap rule file decides the risk of every other file (risk: high)"
    paths: [".riskmap.yml", "**/.riskmap.yml"]
    verdict: { claude: comments, seats: 3 }
```

`"!docs"` and the folder rule are there because the two glob dialects differ in one place: in Claude Approvals `docs/**` also matches the path `docs` itself (a symlink or a submodule), in Riskmap it does not. Where the exporter knows the folder, the policy asks exactly what Riskmap decides.

The result is a starting point that you edit further, not a finished policy:

- **Each risk level becomes one verdict.** By default `low` lets Claude approve with the author alone, `medium` takes the author and one more person, `high` the author and two more.
- **It only observes.** The file carries `mode: observe`, so nothing is enforced until you delete that line (or pass `--enforce`).
- **Only `risk` is exported.** Dimensions of your own have no counterpart; the exporter says so on standard error.
- **Partial configs are folded into the root policy,** with their directory in front of each glob. A policy file in a subdirectory would replace the rules above it instead of adding to them.
- **It warns at the limits of the format,** such as 256 patterns per rule and 448 KiB per file.

Keep the mapping in the rule file, so that every run gives the same policy:

```yaml
# .riskmap.yml
x-claude-approvals:
  verdicts: { low: "approves:1", medium: "comments:2", high: "comments:3" }
  enforce: false        # true leaves out "mode: observe"
  code-review: false    # true names claude/code_review in every rule (billed)
```

The flags `--verdict LEVEL=CLAUDE:SEATS`, `--enforce` and `--code-review` override these settings for one run.

A generated file goes stale when the rules change. In CI, `riskmap-to-claude-approvals --check .claude/approvals.yml` fails with exit code 3 if the file differs from what the rule file gives today.

**Why beta:** the translation follows the documentation of Claude Approvals and is tested against Riskmap's own matcher, but no generated file has been loaded by Claude Approvals itself yet, which needs a Claude Team or Enterprise plan. Read the result before you merge it.

`riskmap-to-claude-approvals --help` lists all options.

## Status

Riskmap is a draft. The format is specified in [`SPEC.md`](SPEC.md) (v1, draft 0.3) and may still change.

Working today: `check`, `classify` and `validate`, rule files in subdirectories, the checks against the file tree, the GitHub Action, the pre-commit hooks, a language-neutral [conformance suite](conformance/README.md) and, as a beta, the exporter `riskmap-to-claude-approvals`. Not there yet: a backtest against past pull requests, an install script and an npm package.

## Further reading

- [`SPEC.md`](SPEC.md): the exact definition of the format, the evaluation and the JSON result. Read this if you build a tool on top of Riskmap.
- [`docs/prior-art.md`](docs/prior-art.md): the survey the design is based on: 53 existing tools and in-house scripts, 51 of them read in their code, and where they disagree.
- [`conformance/`](conformance/README.md): cases that any implementation of the spec can run, whatever its language.
- [`tests/`](tests/README.md): the example projects with their expected results, which double as the acceptance tests of the CLI.
- [`CONTRIBUTING.md`](CONTRIBUTING.md): branch model (gitflow) and the checks every pull request has to pass.
- [`AGENTS.md`](AGENTS.md): how the code is organised, for contributors and coding agents.

## Development

```sh
go test ./...
go build ./cmd/riskmap
sh scripts/coverage.sh     # test coverage, must stay at 99 % or above
```

## License

See [`LICENSE`](LICENSE).
