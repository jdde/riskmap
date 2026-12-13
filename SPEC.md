# `.riskmap.yml` – Riskmap specification, v1 (Draft 0.3)

Dated 2026-12-12. Based on a survey of 53 implementations and proposals, 51 of them read in their code (A14 and B31 were not accessible), listed in [`docs/prior-art.md`](docs/prior-art.md). References such as "A4" or "B13" point to the implementation a decision comes from. Appendix A lists what changed since Draft 0.2; every change there is a proposal for review.

The words MUST, MUST NOT, SHOULD and MAY are normative.

## 1. Purpose and scope

The format assigns labels to the files of a repository by pattern. It decides nothing: what follows from the labels (briefing, required review, merge gate) is up to the tool that reads the result.

The specification has three parts:

| Part | Content | Sections |
|---|---|---|
| Format | rule file, glob dialect | 2–4 |
| Evaluation | algorithm, error cases, result format | 5–8 |
| Requirements for tools | policy source, path input, approvals | 10 |

Not part of v1: rules on file content, downgrading by proof, scoring, LLM signals. Section 11 describes how they attach.

Also not part of v1 is who is responsible for a review (who reviews, dev or product). That is settled outside the format, for example in the ticket. The format only says how sensitive a change is. Review responsibility is planned as the first feature of a follow-up version (section 14).

## 2. Rule file

The file is named `.riskmap.yml` and lives in the repository root. Further files of the same name MAY live in subdirectories (section 9). The format is YAML 1.2 without anchors, aliases and tags.

```yaml
version: 1

dimensions:                      # optional; risk is predefined
  domain:    { type: set }
  protected: { type: flag }

default: { risk: high }

rules:
  - id: specs
    match: ["**/*.feature", "specs/**/*.md"]
    labels: { risk: low, domain: [credits] }
    reason: "Business behaviour, no effect at runtime"

  - id: webhooks-in
    match: ["apps/*/src/webhooks/incoming/**"]
    except: ["apps/*/src/webhooks/incoming/**/*.md"]
    labels: { risk: high }
    reason: "External entry points, core flow"

  - id: ci
    match: [".github/workflows/**"]
    labels: { risk: high, protected: true }
    reason: "Rules must not downgrade themselves"

tests:
  - path: "specs/credits/topup.feature"
    expect: { risk: low, domain: [credits] }
  - path: "apps/api/src/webhooks/incoming/stripe.ts"
    expect: { risk: high }
```

Values are typed by the core schema of YAML 1.2. Where the format expects text, a value that this schema reads as a number, a boolean or null (unquoted `123`, `true`, `null`) is an error, and the message SHOULD suggest quoting it. `yes`, `no`, `on` and `off` are text, as YAML 1.2 says. Numbers follow YAML 1.2 as well: `012` is the number 12, `1_000` is text.

### 2.1 Fields

| Field | Required | Meaning |
|---|---|---|
| `version` | yes | Integer. This specification defines `1`. An unknown value is an error. |
| `dimensions` | no | Declares labels beyond `risk`. Root file only. |
| `default` | yes (root) | Labels for paths that no rule matches. MUST contain `risk`, and SHOULD give the strictest `risk`; a validator warns otherwise (section 4). Root file only. |
| `rules` | yes | List of rules, possibly empty. Their order has no meaning. |
| `rules[].id` | no | Stable name for the trace and for tests. Unique per file. If missing, the rule is named by its list index, counted from 0. |
| `rules[].match` | yes | Non-empty list of globs. |
| `rules[].except` | no | List of globs, possibly empty. A path that matches here does not match the rule. |
| `rules[].labels` | yes | At least one label. |
| `rules[].reason` | yes | Non-empty text. Appears in the result. |
| `tests` | no | Expected results for example paths (section 8). |
| `x-*` | no | Keys with the prefix `x-` are reserved for extensions and are ignored by the core evaluation. They are allowed at the top level, in a rule, in a dimension declaration and in a test. |

Any other unknown key, a duplicate key, a duplicate `id` and a glob named twice in the same rule are errors (A4, A6, B3). "Twice in the same rule" counts `match` and `except` together: a glob in both is an error.

Duplicate values in a `set` label are merged without an error. A dimension name MUST NOT start with `x-`.

### 2.2 Dimensions

Every label belongs to a dimension with a type. The type determines how several values are merged.

| Type | Declaration | Value | Merging | Strictest value |
|---|---|---|---|---|
| `ordered` | `values`, non-empty, ascending | one of `values` | maximum | last entry of `values` |
| `set` | no further key | list of strings | union | all values that `default` and the rules name (not those in `tests`) |
| `flag` | no further key | `true` / `false` | logical or | `true` |

`values` on a `set` or a `flag` is an error.

Predefined is:

```yaml
risk: { type: ordered, values: [low, medium, high] }
```

`risk` MUST NOT be redefined. The name `review` is reserved for a follow-up version (section 14) and MUST NOT be declared as a dimension in v1. A label whose dimension is not declared is an error.

All three ways of merging are monotonic: an additional rule can only make a result stricter, never milder. Sections 7 and 9 rely on this. Models: B38 (the strictest per property), B13 (union over matches).

## 3. Glob dialect

The dialect is small on purpose. This is where the surveyed implementations differ most (section F of the inventory).

| Rule | Definition |
|---|---|
| Reference | Path relative to the directory of the rule file, with `/` as separator, without a leading `/` or `./` |
| Anchoring | A pattern MUST match the whole path. A pattern without `/` only matches files directly in the reference directory. |
| `*` | zero or more characters except `/` |
| `?` | exactly one character except `/`. A character is a Unicode code point, not a byte: `?ber` matches `Über`. |
| `**` | only as a whole segment; matches zero or more directories. `a/**` matches everything below `a/`, but not the path `a` itself. `**/x` matches `x` at any depth including the root. |
| Dotfiles | A leading dot is an ordinary character. `*` and `**` also match `.env` and `.github/`. |
| Case | is significant (see section 4 for a validator hint) |
| Not allowed | The characters `!`, `{`, `}`, `[`, `]` and backslash anywhere in a pattern; the segments `.` and `..`; empty segments, which includes a leading or a trailing `/`; an empty pattern. Each of these is an error. A file with such a character in its name can only be matched with `*` or `?`. |
| Compared | the byte sequence of the path as UTF-8, without Unicode normalisation |

Exceptions are expressed with `except`, not with negation (A4, B11).

**Spelling of a path.** Paths are expected the way git writes them. A path with a segment `.` or `..`, an empty segment (which covers a leading or trailing `/`) or no characters at all is not matched against any rule. It gets the strictest result with the reason `unreadable-path` (section 5.1). Otherwise `./secrets/key` or `x/../secrets/key` would slip past a rule for `secrets/**`. A backslash in a path is an ordinary character.

## 4. Validation

A rule file is invalid if one of the rules from 2, 2.1, 2.2 or 3 is violated. An evaluator MUST reject an invalid file and MUST NOT fall back to defaults. With partial configs, one invalid file makes the whole set of rule files invalid.

A validator SHOULD additionally check against a file tree. Which files count is up to the tool; in a git repository, the tracked files plus new files that are not ignored are a good choice.

| Check | Level | Model |
|---|---|---|
| Every glob in `match` matches at least one existing file. If it would match one when case were ignored, the message says so (open question 6). | warning; an error in strict mode | B13, B19, B33, B36 |
| Every `except` glob takes at least one file out of its rule | note | – |
| All `tests` pass | error | B22 |
| `default` gives the strictest `risk` | warning | – |
| A rule changes no result: every file it applies to gets the same labels or stricter ones from other rules | note | B19 |

Findings of these checks do not make the rule file invalid. Only an error fails validation.

A glob of `match` that matches no file is a warning, because it usually means that the files it was written for were renamed or moved, and the rule no longer protects them. An `except` glob that takes no file out is only a note: the rule gives the same result with it as without it, and such exceptions are often written ahead of time, for files that do not exist yet, such as a test next to a source file.

## 5. Evaluation

The input is a set of paths and a completeness flag. The output is a result as described in section 6.

For each path:

1. Find all rules of all rule files in effect (section 9) where a `match` glob matches and no `except` glob matches.
2. Add the built-in rules that match (section 7).
3. If no rule from step 1 matches, the labels from `default` apply. Built-in rules alone do not prevent the default.
4. Merge the labels of all sources in effect, per dimension (2.2).

The result for the whole change is the merge of the results of all paths.

There is no first match. The order of the rules, of the files and of the paths MUST NOT affect the result. Eight surveyed implementations use first match; there an early broad rule beats a later strict one (B2, B4, B15, B18).

A dimension that no source in effect names has no value. This happens when the matching rules only name other dimensions, because then `default` does not apply.

### 5.1 Special cases

Every case has a fixed result and its own reason in the trace. "Strictest result" means: in every dimension the strictest value according to 2.2.

| Case | Result | `status` | Reason |
|---|---|---|---|
| Path matches no rule | `default` | `ok` | `default` |
| Set of paths is empty | `default` | `ok` | `empty-change` |
| Set of paths is incomplete | strictest result | `incomplete` | `incomplete-input` |
| Path cannot be represented (invalid UTF-8, contains NUL) or is not spelled as section 3 requires | strictest result for this path | `ok` | `unreadable-path` |
| Rule file is missing | no label result | `no-config` | `no-config` |
| Rule file is invalid | no label result | `invalid-config` | `invalid-config` |

With `no-config` and `invalid-config` there are no dimensions from which a strictest result could be derived. A tool that derives gates MUST treat both like the strictest handling it knows (section 10). A partial config without a rule file in the root counts as a missing rule file. An empty set of paths never gives a lower level than `default`; eleven surveyed implementations classify it as the lowest level.

## 6. Result format

The result is JSON. The trace is mandatory: it is the basis for briefings and audits. For the example in section 2 and the paths `specs/credits/topup.feature` and `apps/api/src/webhooks/incoming/stripe.ts`:

```json
{
  "riskmap": 1,
  "status": "ok",
  "policy": { "ref": "4f2a…", "files": [{ "path": ".riskmap.yml", "sha256": "8479…" }] },
  "dimensions": {
    "domain": { "type": "set" },
    "protected": { "type": "flag" },
    "risk": { "type": "ordered", "values": ["low", "medium", "high"] }
  },
  "labels": { "domain": ["credits"], "protected": false, "risk": "high" },
  "paths": [
    {
      "path": "apps/api/src/webhooks/incoming/stripe.ts",
      "labels": { "domain": [], "protected": false, "risk": "high" },
      "because": [
        { "kind": "rule", "config": ".riskmap.yml", "rule": "webhooks-in", "glob": "apps/*/src/webhooks/incoming/**", "reason": "External entry points, core flow" }
      ]
    },
    {
      "path": "specs/credits/topup.feature",
      "labels": { "domain": ["credits"], "protected": false, "risk": "low" },
      "because": [
        { "kind": "rule", "config": ".riskmap.yml", "rule": "specs", "glob": "**/*.feature", "reason": "Business behaviour, no effect at runtime" }
      ]
    }
  ]
}
```

| Field | Meaning |
|---|---|
| `riskmap` | version of the result format, `1` |
| `status` | `ok`, `incomplete`, `no-config`, `invalid-config` |
| `policy` | `ref`: the commit the rule files were read from (10.1); missing when they were read from a working directory. `files`: path and SHA-256 of every rule file that was read, the root file first, then the others in byte order of their path (B39). |
| `dimensions` | the declared dimensions with `risk`, each with its `type`, and for `ordered` its `values` from mildest to strictest. A tool can compare levels without reading the rule file. |
| `labels` | result for the whole change |
| `because` | only for `empty-change` and `incomplete-input`, which belong to no single path: the reason for the whole result |
| `paths[]` | one entry per path, sorted by the bytes of the path; a path given twice appears once |
| `paths[].path` | the path as text. Bytes that are not valid UTF-8 are replaced with U+FFFD. |
| `paths[].path_base64` | only for a path that is not valid UTF-8: its exact bytes in base64. Two such paths can look the same after the replacement. |
| `paths[].because[]` | the trace: `kind` (`rule`, `default`, `builtin`, `unreadable-path`), and where it applies `config` (the rule file), `rule` (its `id` or index), `glob` and `reason` |
| `errors` | with `invalid-config`: list with `file`, `line`, `column` and `message`. Line and column start at 1 and are missing for a problem without a position. |

In every `labels` object, a `set` dimension is always written (empty as `[]`), a `flag` always (`false` unless set), an `ordered` dimension only when it has a value (5). `set` values are written sorted.

The trace of a path lists the matching rules ordered by rule file (as in `policy.files`) and within a file by `rule`, then `default`, then `builtin`. For a rule it names the first glob of `match`, in the order of the list, that matches. A rule without an `id` is named by its index, so swapping two such rules changes the trace but not the labels.

The same input MUST give byte-identical output.

## 7. Self-protection

Protecting the rule file is part of the format and not a rule someone can forget. Only eight of the surveyed implementations hard-wire it (A2, A6, A13, B1, B2, B3, B34, B39).

Built-in rule, always active, cannot be switched off:

| Path | Effect |
|---|---|
| `.riskmap.yml` in any directory | strictest value in every `ordered` and `flag` dimension; `set` dimensions get the values from `default` |

The values from `default` are added to a `set` even when a rule matches the rule file and the default would otherwise drop out. The built-in rule applies to the path whether or not the file exists in the base: adding a partial config is a change at the strictest level too.

The reason in the trace is `builtin` with `rule: "riskmap-config"`. A repository protects further paths (workflows, CODEOWNERS, agent instructions) with its own rules; tools MAY bring additional built-in rules and MUST mark them as `builtin` in the trace.

The second part of self-protection is the policy source (section 10.1).

## 8. Tests in the rule file

`tests` records example paths with their expected result. `expect` is a subset: dimensions it names must match exactly, dimensions it does not name are not checked. A dimension in `expect` that the rule files do not declare is an error.

```yaml
tests:
  - path: "docs2/readme.md"        # near miss: must not count as docs/
    expect: { risk: high }
```

Tests run against single paths, without a file tree. They make rule changes reviewable and serve as examples for readers (B22, B16).

In a partial config, `path` is relative to the directory of that file, and the test is evaluated with all rule files in effect, not only its own.

## 9. Partial configs in a monorepo

A `.riskmap.yml` in a subdirectory applies to all paths below it.

| Rule | Definition |
|---|---|
| Reference | Globs are relative to the directory of the partial config. A path outside that directory is never matched by its rules. |
| Allowed fields | `version`, `rules`, `tests`, `x-*`. `default` and `dimensions` are errors there. Labels use the dimensions of the root file. |
| Effect | Its rules are added to those of the root file and of all configs on the way there. |
| Default | The root default only drops out for a path when some rule of some config in effect matches. |
| Ids | unique per file; the trace names the file in `config` |
| Source | The partial configs are read from the same commit or working directory as the root file (10.1). |

Because all merging is monotonic, a partial config can only make things stricter. It can neither cancel a root rule nor lower a label. That needs no check of its own; it follows from section 5 (compare B3, B15).

One peculiarity: if a partial config matches a path with a mild rule, the strict root default drops out for that path. This is intended: a project classifies its own files, as a rule in the root file could. It is the only place where a partial config can lower a result compared with the root file alone, and the change that adds such a rule is itself at the strictest level (section 7). Decided for Draft 0.3, see open question 1.

## 10. Requirements for tools

A tool conforms if it implements the evaluation of section 5, writes the result of section 6 and keeps to the following points.

### 10.1 Policy source

- The rule files MUST be read from the merge base or the base SHA of the change, never from the head. A change is thus judged by the rules that were in force before it (A6, B3, B4, B9, B28, B32, B33).
- The code of the evaluator MUST NOT come from the head of the change.
- For stacked PRs the default branch MAY be used instead (B2). The result names the ref that was used in `policy.ref`.

### 10.2 Path input

- For renames both the old and the new path count. Deleted files count (A1, A6, A7, A9). A tool that reads git switches rename detection off (`--no-renames`) or lists both paths itself. For a copy only the new path counts; the source of a copy does not change.
- Paths are read NUL-separated, never in git's quoted form (B4, A13).
- A tool that reads paths from a patch (diff text) cannot avoid git's quoted form there. It MUST decode the quoting (C-style escapes inside `"…"`), and it MUST abort without a result if it cannot read the patch safely.
- A tool on Windows MAY turn `\` into `/` in paths that a person typed. Paths from git are never changed.
- If the tool cannot show that the list is complete (for example an API limit of 3000 files, or a mismatch in counts), it MUST mark the input as incomplete.

### 10.3 Derived decisions

- A tool that derives gates MUST treat `incomplete`, `no-config`, `invalid-config` and a crash of its own like the strictest handling. A missing result is never an approval.
- Auto-merge SHOULD be switched off before the evaluation and only be re-enabled after a result (B28, B6).
- The result SHOULD be recomputed at merge time instead of trusting a label that was set earlier (B11, B18).
- Within one change, a result that was reached once SHOULD NOT drop automatically (B3, B35).

### 10.4 Approvals

- An approval MUST be bound to the head SHA it was given for (B5, A4, A2).
- It MAY survive a merge of the base branch if that merge is free of conflicts and the machine-made merge result corresponds to the commit (B32, B10).
- Approvals by the author and by bots do not count as human approval (A2, B40).
- After an approval the corresponding check MUST be evaluated again (B26).

### 10.5 Override

The classification follows only from the changed paths. Author, PR text and commit messages MUST NOT affect it. A human override is not part of the format. A tool that offers one MUST record who set it when and for which head SHA, and MUST NOT allow the author to set it.

## 11. Extensions outside the core

These features occurred in the surveyed implementations and are not standardised in v1. They attach through `x-*` keys and additional `because` entries.

| Extension | Rule for tools | Model |
|---|---|---|
| Rules on changed lines (added, removed) | May only make stricter. Content that cannot be read counts as a match. | A4, A6, B8, B24 |
| Size, number of affected projects | May only make stricter. | A6, B30 |
| LLM assessment | May only make stricter. An error of the model counts as the strictest value. | A13 |
| Downgrading by proof (pure revert, change only in test blocks) | Only with machine-checkable evidence that is part of the result. | B12, B8 |
| Generating CODEOWNERS, `labeler.yml` or an approval policy | Generate from the rule file instead of maintaining in parallel. A generator MUST NOT make a path milder than the evaluation does; a mapping it needs lives under an `x-*` key. | A4, C1, B26 |
| Matching by build-system projects or tags (Nx) | Resolve the tags into globs before the evaluation; the trace names the globs. | C1 |
| Expected action per level | Describe under an `x-*` key what a person does per value; tools show it in briefings. | B21, A6 |
| Report-only mode | Compute the result and report deviations without blocking. | B8, B25 |

## 12. Conformance tests

A test suite belongs to the specification. It lives in [`conformance/`](conformance/README.md) of the reference repository, with its format and comparison rule. Minimum scope, each case with rule files, set of paths and expected JSON:

| Area | Cases |
|---|---|
| Glob | `*` does not cross `/`; `**` matches zero directories; a pattern without `/` only in the root; dotfiles; case; near misses (`appx/`, `docs2/`); `?` as one code point |
| Invalid globs | `!`, `{}`, `[]`, backslash, `.`, `..`, empty segment, leading and trailing `/` |
| Merging | a broad mild rule before and after a narrow strict rule gives the same result; `set` forms the union; `flag` is or-ed |
| `except` | an exception only applies to its own rule |
| Special cases | all six rows from 5.1, including paths in another spelling |
| Self-protection | change to the root config and to a partial config; a mild rule on `.riskmap.yml` does not lower |
| Partial configs | relative globs; `default` in a partial config is an error; a partial config makes stricter |
| Paths | space, quotation mark, line break, non-ASCII, U+2028 in the file name; no Unicode normalisation |
| Schema | unknown key, duplicate `id`, unknown dimension, declaration of `review`, value outside `values`, missing `reason`, unquoted non-text values |
| Determinism | swapping the order of rules and paths gives byte-identical output (apart from `policy`, whose hash follows the file) |

## 13. Open questions

Each question carries a proposal of Draft 0.3 with its reason. A proposal becomes part of the specification once the review of this draft accepts it.

1. **Default and partial configs.** Should a partial config be allowed to replace the root default for its paths, or should the default be a floor that only the root file can go below?
   **Decided for Draft 0.3: it may,** as Draft 0.2 described (section 9). A floor would force every mild rule of a project into the root file, which defeats partial configs. The change that adds a mild rule is itself at the strictest level, so it cannot pass unnoticed.
2. **Risk levels.** `risk` is fixed to `low`/`medium`/`high` so that tools share the same meaning. Some implementations have a fourth level for irreversible things (A4 `one-way-door`, A2 `CRITICAL`).
   **Proposal: keep three levels and model irreversibility as a `flag` dimension** that a repository declares, such as `irreversible: { type: flag }`. Every mapping from levels to actions (a `--fail-on`, a verdict per level) would change with a fourth level; a flag adds information without moving the scale. If several tools come to use the same flag name, a follow-up version can predefine it.
3. **Review responsibility.** Removed from v1 (decision of 2026-11-17), planned as the first feature of the follow-up version. See section 14.
4. **Expectation per level.** Should a dimension be able to describe what a person does per value (read the whole diff, read a summary)? Models: B21, A6 `guide`.
   **Proposal: not in the core of v1,** but as an extension under an `x-*` key (section 11). The format classifies; what a person does is a decision of the tool or the team. If the extension proves itself, a follow-up version can take it over.
5. **Organisation-wide floors.** Is an `extends` to a central rule file needed (B3, A7), or is it enough that tools bring additional built-in rules?
   **Proposal: no `extends` in v1.** Tools MAY bring additional built-in rules (section 7), which gives an organisation its floor without a network reference in the format. An `extends` would raise questions v1 cannot answer yet: which version of the central file counts, and what happens when it cannot be fetched.
6. **Case.** The draft treats case as significant. On macOS and Windows a path in different case can mean the same file (B30 therefore lowercases before matching). Is a lint enough, or should the format become case-insensitive?
   **Proposal: stay case-sensitive, with a lint.** Git compares paths case-sensitively, and a case-insensitive format would make `README.md` and `readme.md` one path on Linux too. The validator warns when a glob matches no file but would match one if case were ignored (section 4).
7. **Relation to Nx.** Should rules be able to match Nx projects or tags besides globs (C1)?
   **Proposal: an extension that resolves tags into globs before the evaluation** (section 11). The core then stays independent of any build system, and the trace still names globs.
8. **Backtest.** Before adoption, run the rules against the last 100 PRs and measure how many would be routed differently (B14, B30). Does a backtest command belong to the reference tool?
   **Proposal: it is a concern of tools, not of the format.** The result of section 6 per pull request is enough to build one; the specification does not need its own output format for it. The reference tool may offer it.
9. **Mild default** (new in Draft 0.3). May `default` give less than the strictest `risk`?
   **Proposal: yes, it stays valid,** but `default` SHOULD give the strictest `risk` and a validator warns otherwise (sections 2.1 and 4). Some repositories classify every path on purpose and want a milder default; making it an error would push them to a catch-all rule, which hides the same choice.

## 14. Outlook on follow-up versions

The order is a plan, not a promise. Every follow-up version stays backwards compatible: a valid v1 file stays valid and gives the same result.

### 14.1 First feature: review responsibility

In v1 Riskmap only says how sensitive a change is. Who reviews it comes from the ticket. The first feature planned after v1 is a predefined dimension for responsibility:

```yaml
review: { type: set }        # predefined from the follow-up version on

rules:
  - id: specs
    match: ["**/*.feature", "specs/**/*.md"]
    labels: { risk: low, review: [product] }
    reason: "Business behaviour, validated by the product owner"
```

v1 is prepared for this:

- The type `set` with union over all matches already exists (2.2).
- The name `review` is reserved in v1: a v1 file MUST NOT declare a dimension of its own with this name. So no repository collides with the later meaning.
- Whoever wants to try out responsibility in advance declares their own `set` dimension under another name, for example `audience`.

Open for the follow-up version:

| Question | Models |
|---|---|
| What is an audience: just a name, or team and people in the format? | B32 (logins per role), A9 (teams) |
| Is `all-of`/`any-of` needed, or is the union enough? | A9 |
| How does responsibility from the Riskmap relate to that from the ticket: floor, addition or suggestion? | B12, A2 (path as a floor under a declaration) |
| Does responsibility depend on the level (required only from `high`)? | B13 |

### 14.2 Further candidates

In the order the surveyed implementations suggest: rules on changed lines (11), organisation-wide floors via `extends` (open question 5), a description of the expected action per level (open question 4), matching by Nx projects and tags (open question 7).

## Appendix A. Changes from Draft 0.2

Most changes write down what the reference CLI had decided provisionally, so that every implementation decides the same way. Each is a proposal for the review of this draft.

| Section | Change | Reason |
|---|---|---|
| 2 | Values are typed by the YAML 1.2 core schema; unquoted `123`, `true`, `null` where text is expected are errors; `yes`/`on` are text; `012` is 12, `1_000` is text | YAML libraries disagree (YAML 1.1 reads `yes` as true and `012` as 10); the format must not depend on the library |
| 2.1 | `x-*` allowed at the top level, in a rule, in a dimension and in a test; a dimension name must not start with `x-` | Draft 0.2 did not say where extensions may appear |
| 2.1 | A glob twice in one rule counts across `match` and `except` | A glob in both lists makes the rule match nothing there |
| 2.1 | `rules: []` and an empty `except` are valid; duplicate `set` values are merged; a rule without `id` is named by its index from 0 | Unspecified until now |
| 2.1, 4, 13 | `default` SHOULD be the strictest `risk`; a validator warns (open question 9) | The README already recommends a high default; Draft 0.2 allowed `default: { risk: low }` without comment |
| 2.2 | `values` on a `set` or `flag` is an error; the strictest `set` value comes from `default` and the rules, not from `tests` | Unspecified until now |
| 3 | `?` is one code point; `!`, `{`, `}`, `[`, `]` and backslash are errors anywhere in a pattern; a segment `.` and a trailing `/` are errors; `a/**` does not match `a` | Draft 0.2 only named some of these, and only at the start |
| 3, 5.1 | A path with `.`, `..` or an empty segment gets `unreadable-path` | `./secrets/key` would otherwise slip past `secrets/**` |
| 4 | Validator checks with levels as implemented, an `except` glob that takes no file out being a note; the case hint; a covered rule is defined by its effect on the files | Implemented in `riskmap validate`; the hint answers open question 6 |
| 5 | A dimension that no source names has no value | Follows from step 3, but was not stated |
| 5.1 | "twelve" implementations with the lowest level for an empty change becomes eleven | B32 gives its strictest tier there |
| 6 | New fields `dimensions`, top-level `because`, `path_base64`; shape of `labels`; order of `paths`, `policy.files` and the trace; first matching glob; `policy.ref` missing for a working directory; the example shows real output of the reference CLI | Without `dimensions` a tool cannot compare levels; without `path_base64` two invalid paths can look the same; the rest was implicit |
| 7 | "Only four" implementations with hard-wired self-protection becomes eight | Round 2 of the survey found A13, B1, B34 and B39 |
| 7 | `set` values from `default` are added even when a rule matches the rule file; the built-in rule also applies to a new rule file | Otherwise a rule on `.riskmap.yml` would drop the default's values |
| 8 | Tests in a partial config use paths relative to it and run with all rule files; an undeclared dimension in `expect` is an error | Needed for partial configs |
| 9 | Open question 1 decided; ids unique per file; partial configs read from the same source as the root file; a partial config without a root file counts as `no-config` | Implemented in the reference CLI |
| 10.2 | Decoding of git's quoting for patches; copies; `\` on Windows | Draft 0.2 forbade the quoted form, but a patch cannot avoid it |
| 11 | Approval policies as a generation target; Nx tags and the expected action per level as extensions | Proposals for open questions 4 and 7 |
| 12 | The suite exists in `conformance/`; its scope grew with the cases above | – |
| 13 | A proposal for every open question; new question 9 | For review |
| Header | "53 surveyed implementations" becomes 53 listed, 51 read | A14 and B31 were never accessible |
