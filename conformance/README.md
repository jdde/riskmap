# Conformance suite

Cases that any implementation of the Riskmap specification can run, whatever its language. They cover the minimum scope of section 12 of [`SPEC.md`](../SPEC.md): globs, invalid rule files, merging, `except`, the special cases, self-protection, partial configs, unusual paths and determinism.

The expectations were derived by hand from the specification, not copied from the output of the CLI. The CLI in this repository runs them with `go test ./tests/` (`tests/conformance_test.go`).

## Files

| File | Content | Sections of the spec |
|---|---|---|
| `cases/glob.yml` | the glob dialect | 3 |
| `cases/invalid.yml` | rule files an evaluator must reject | 2, 3, 4 |
| `cases/valid.yml` | unusual rule files an evaluator must accept | 2, 2.1 |
| `cases/merging.yml` | merging, `except`, order of the rules | 2.2, 5 |
| `cases/special-cases.yml` | the six special cases | 5.1 |
| `cases/self-protection.yml` | the built-in rule for `.riskmap.yml` | 7 |
| `cases/partial-configs.yml` | rule files in subdirectories | 9 |
| `cases/paths.yml` | unusual characters, no Unicode normalisation | 3, 6 |

## Format of a case

Each file is a YAML list of cases. A case has these keys:

| Key | Required | Meaning |
|---|---|---|
| `name` | yes | unique within the file |
| `files` | yes | the rule files, as a map from path to content. `.riskmap.yml` is the root file. Without it the result is `no-config`. |
| `paths` | no | the changed paths, as text |
| `paths_base64` | no | further paths as base64, for bytes that are not valid UTF-8 |
| `incomplete` | no | `true` if the set of paths is incomplete. Default `false`. |
| `expect` | yes | the expected result in the format of section 6 |

The rule files are read as they are, from the working directory: `policy.ref` is not set. A few cases share an expectation through a YAML anchor (`&name` and `*name`).

## Comparison rule

An implementation passes a case if its result conforms to `expect`:

- **Objects** need only the keys that `expect` names. Further keys are ignored, so the trace can be checked without its `reason`, for example.
- **A `labels` object** is the exception: it must have exactly the dimensions that `expect` names. Otherwise a missing value would go unnoticed.
- **Lists** must have the same length, and their entries are compared one by one in order. `paths` is sorted by the bytes of the path, so the order is part of the expectation.
- **Other values** must be equal.

In addition, an implementation evaluates every case a second time with the paths in reverse order. The output must be byte-identical (section 6). For two rule files that only differ in the order of their rules, the suite gives both cases the same expectation (`merging.yml`); their outputs differ only in `policy`, because the files hash differently.

For an invalid rule file the cases only expect `status: invalid-config`. Which problems a tool reports and how it words them is up to the tool.

## Adding a case

Derive the expectation from the specification, not from the output of an implementation. Where the specification leaves something open, the case documents the decision of the current draft, and the draft names it.
