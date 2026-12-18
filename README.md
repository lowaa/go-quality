# go-quality

Shared quality tooling for the lowaa Go repos: pinned linters, coverage and mutation ratchets, security scans, and reusable CI. Each repo pins one version of it in `tools/go.mod`. A fix lands here once, and reaches a repo when its pin moves.

It started as go-fsm's `tools/`.

## Putting a repo on it

```sh
scripts/adopt.sh ../go-db v0.1.0     # copies template/ in, pinned to the release
cd ../go-db
./test.sh                            # lint, vet, tests
./quality.sh --rebaseline            # start the coverage baseline
./mutation.sh --rebaseline --packages=./a,./b   # and the mutation one, for the packages listed in mutation_baseline/packages.txt
```

Run `adopt.sh` on a clean tree and review the diff. It overwrites go-quality's files (the entrypoints, the pin, Dependabot). A workflow that already exists keeps the repo's contents, since that is where a repo sets the reusable workflows' inputs (`timeout-minutes`, say): only its go-quality pin moves, and `adopt.sh` prints how it differs from the template, so a change go-quality makes there can be taken by hand. Rerun it with a new version to move a repo to that release. A repo then carries:

| Path | |
|---|---|
| `test.sh`, `quality.sh`, `mutation.sh`, `scan.sh` | The entrypoints, each one line through `tools/goquality.sh`. CI runs the same ones. |
| `tools/go.mod`, `tools/go.sum`, `tools/goquality.sh` | The pin. `goquality.sh` finds the pinned go-quality in the module cache and runs its script. |
| `goquality.env` | Optional settings, below. |
| `quality_baseline/coverage.txt`, `mutation_baseline/` | The repo's own baselines. |
| `.github/workflows/{ci,codeql,mutation}.yml` | Callers of go-quality's reusable workflows, pinned by SHA. The repo's to edit; `adopt.sh` moves only the pin. |
| `.github/dependabot.yml` | Weekly grouped updates, with a two-week cooldown for third-party ones. In `tools/` it moves only the go-quality pin. |
| `CONTRIBUTING.md`, `CLAUDE.md` | Seeded when the repo has none. |

The scripts need bash, GNU coreutils, util-linux (`setsid`), procps (`ps`, `pkill`) and docker (shellcheck runs from its pinned image), as on Linux and in CI. The first run builds the pinned tools into `~/.cache/go-quality/`, which takes a few minutes.

### Moving a repo onto go-quality

A repo that already has its own tooling (go-fsm's `tools/`) removes it first, as `adopt.sh` refuses to run while `tools/` holds anything but the pin:

- `tools/` apart from `go.mod` and `go.sum`: the old CLI, scripts, `revive.toml` and `tools/quality_baseline/`. The tools module has no code any more, so it has no baseline.
- `staticcheck.conf`: go-quality passes the checks on the command line, which overrides any config file.
- `.github/actions/setup/`: the reusable workflows set up Go themselves.
- Code scanning keeps alerts under the old SARIF categories (go-fsm's `govulncheck-go-fsm` and `govulncheck-tools`). go-quality uploads under `govulncheck` and `gitleaks`, so delete the old categories' alerts once the new ones appear.

Then run `adopt.sh`, and move any repo-specific setting into `goquality.env`.

### Settings: `goquality.env`

Sourced by the scripts, if the repo has one:

| Variable | Default | |
|---|---|---|
| `GOQUALITY_MODULES` | none | Nested modules to check too, space separated, relative to the root. Each needs a `go.mod`. Mutation testing and the uploaded govulncheck report cover only the root module. |
| `GOQUALITY_COVERAGE_EXCLUDE` | none | Extended regexp of import paths left out of coverage, e.g. `/prototypes(/\|$)`. |
| `GOQUALITY_TEST_EXTRA` | none | A script, relative to the root, that `test.sh` runs after the Go tests: a repo's other tests, such as an e2e suite. It runs in full even when `test.sh` is given `go test` arguments such as `-run`. |
| `GOQUALITY_DOC_EXEMPT` | none | Extended regexp of import paths ST1000 skips, beyond `internal/`, commands and packages whose name ends in `test` (which, by name alone, includes one called `latest`). |

Mutation tuning goes in `goquality.env` too, so CI gets it: `MUTATION_TIMEOUT_COEFFICIENT` (default 10), `MUTATION_WORKERS` (default up to 4) and `MUTATION_PACKAGE_TIMEOUT` (seconds, default 1500). The CI job's own limit is the `timeout-minutes` input of `reusable-mutation.yml` (default 120), set in the repo's `mutation.yml`.

### Changing go-quality and a repo together

Point the repo at a local checkout: `GOQUALITY_DIR=../go-quality ./test.sh`. With `GOQUALITY_GOWORK=<path to a go.work>` the scripts use that workspace instead of checking each module alone, e.g. to lint a library against a sibling's unreleased change. CI sets neither.

### Releasing

Tag `vX.Y.Z` on main. Before v1, a minor release may add a check or bump a tool that reports new findings: say so in the release notes, and each repo fixes them in the Dependabot pull request that brings it.

The reusable workflows and the scripts meet at an interface, and a repo's two pins (the workflows' SHA and `tools/go.mod`) arrive in separate Dependabot pull requests. Keep that interface working across one release in either direction, or say in the release notes that both pull requests must be merged together. The interface covers:
- the entrypoint names (`test.sh`, `quality.sh`, `scan.sh`, `mutation.sh`)
- the report names (`govulncheck-root.sarif`, `gitleaks.sarif`)
- the cache path (`~/.cache/go-quality`)
- the variables the workflows set (`SCAN_REPORT_DIR`, `SCAN_BASE_REF`, `MUTATION_REPORT_DIR`)

## Lint

`lint.sh` runs over the repo's Go modules and every shell script. **Any finding fails**: there is no baseline of old findings.

| Tool | Version | License | Checks |
|---|---|---|---|
| gofmt | the toolchain's | BSD-3-Clause | formatting |
| staticcheck | 0.8.2 | MIT | every check, the style ones included (`-checks all`). ST1000, a package doc comment, only on exported packages, and not on test helpers (a package whose name ends in `test`, such as `dbtest`) or `GOQUALITY_DOC_EXEMPT` |
| errcheck | 1.30.0 | MIT | an error dropped any way but `_ =` |
| gosec | 2.30.0 | Apache-2.0 | security rules, not in tests; not G104 (errcheck's) |
| gocognit | 1.3.0 | MIT | cognitive complexity over 20, not in tests |
| revive | 1.17.1 | MIT | `scripts/revive.toml`: at most 60 statements or 100 lines per function (not tests), 4 levels of nesting, 6 parameters, `context.Context` first |
| shfmt | 3.14.1 | BSD-3-Clause | shell formatting, `-i 2 -ci -sr` |
| shellcheck | 0.11.0 | GPL-3.0 | every check, following `source`. It's a dev-only tool, run from its image pinned by digest, and never a dependency. |

**Why gocognit 20, not SonarQube's 15:** Go's `if err != nil { return }` after most calls scores a point each, and more when nested. At 20, a function with ordinary error handling and one real decision passes, and one that nests loops and branches three deep doesn't.

**A deliberate exception** is suppressed at that one place, with the reason, in the tool's own syntax:

| Tool | Suppression |
|---|---|
| staticcheck | `//lint:ignore SA1019 <reason>` above the line |
| errcheck | none: write `_ = f()`, or `defer func() { _ = f() }()` |
| gosec | `// #nosec G304 -- <reason>` on the line |
| gocognit | `//gocognit:ignore` on its own line above the function, exactly so (no space, nothing after it), with the reason on the line above |
| revive | `//revive:disable-next-line:<rule> <reason>` |
| shellcheck | `# shellcheck disable=SC2086 # <reason>` above the line |
| shfmt | none: format the script with `shfmt -w -i 2 -ci -sr` |

## Coverage: `quality.sh`

This runs each module's tests once, with `-coverpkg` set to all of the module's packages, so a package's coverage counts what any test reaches. `ratchet coverage` then compares the result with the module's `quality_baseline/coverage.txt`.

- **Regresses when** a package or the total is more than 0.1 points below its baseline, or a package that isn't in the baseline is under **80%**. Generated files (`// Code generated ... DO NOT EDIT.`) are left out. So is anything `GOQUALITY_COVERAGE_EXCLUDE` names, such as compile-only stubs.
- **After an improvement,** run `./quality.sh --prune`. It raises entries that improved, adds new packages that reach 80%, and drops packages whose source is gone. It never lowers anything.
- **`./quality.sh --rebaseline`** accepts the current numbers, whatever they are. Only do it deliberately, alone in its commit, with the commit message saying why.

## Mutation testing: `mutation.sh`

gremlins (v0.9.2, Apache-2.0) changes the code one way at a time (`<` to `<=`, `+` to `-`, ...) and runs the package's tests. A mutant the tests don't notice is a **survivor**: a line the tests run but don't check. The run lists each survivor as `file:line:column TYPE`.

- **Score:** caught / (caught + survived), where caught is KILLED, TIMED OUT (gremlins' timeout) or RUN TIMED OUT (the test binary's `-timeout`). The mutants the tests reached no verdict on are left out: NOT COVERED (coverage already gates that), NOT VIABLE (it doesn't build), ERRORED (the tests crashed or didn't start; the run lists how many per package), FLAKY and SKIPPED (below).
- **Mutators:** ARITHMETIC_BASE, CONDITIONALS_BOUNDARY, CONDITIONALS_NEGATION, INCREMENT_DECREMENT and INVERT_NEGATIVES, set one by one in `mutation.sh`, so a gremlins release that changes its defaults doesn't move every repo's scores. gremlins v0.9 also turns on INVERT_ASSIGNMENTS, INVERT_BWASSIGN, INVERT_LOGICAL and REMOVE_SELF_ASSIGNMENTS by default; they stay off until a release enables them on purpose.
- **A mutant that can't be killed** (a defensive check for an unreachable case) is suppressed at that one place, with the reason: `//nomutant:<type> <reason>` at the end of its line, or `//nomutant:all` (gremlins' [directive](https://gremlins.dev/latest/usage/nomutant-directive/)). It is then SKIPPED.
- **Regresses when** a package is more than 2 points below its baseline, a new package is under 80%, or a package that was run, and is in the baseline, has no mutants the tests decided (all of them in code no test covers). `--prune` and `--rebaseline` work as in `quality.sh`. A baseline package left out of a run (`--packages`) is left alone, unless its source is gone, when `--prune` drops it.
- **Packages are directories,** relative to the module root (`./engine`), not patterns: gremlins mutates a whole directory tree, so a subpackage's mutants would come out "not covered" and silently drop out of its parent's score.
- **Adding a package:** add it to `mutation_baseline/packages.txt` with its first tests, then run `./mutation.sh --rebaseline --packages=<it>`.
- **What it starts, it stops.** Each gremlins run is a session of its own, with stdin from `/dev/null`, its output to the run's log and no other file descriptor of the caller's, so a mutant's tests never hold a lock the caller took (`flock LOCK ./mutation.sh`). However the run ends, normally, on an error or on SIGHUP, SIGINT or SIGTERM (even one that arrives while a run is starting), whatever is left in the session is killed before `mutation.sh` exits: gremlins kills a timed-out mutant's process group, and a test process that starts a group of its own would run on. A test process that starts a session of its own escapes that kill too, but not the lock.
- **Tuning:** `MUTATION_TIMEOUT_COEFFICIENT` (default 10), `MUTATION_WORKERS` (default up to 4) and `MUTATION_PACKAGE_TIMEOUT` (seconds, default 1500).

## Security scans: `scan.sh`

`scan.sh` is report-only: a finding never fails it; only a scanner that breaks does. In CI the SARIF is uploaded to GitHub code scanning, beside CodeQL's.

govulncheck can list one call stack more than once in a finding, and code scanning rejects a SARIF file with a repeated stack. `scan.sh` drops the repeats (`cmd/sarif`) before it writes the report, so a local run writes what CI uploads.

| Tool | Version | License | Scans |
|---|---|---|---|
| govulncheck | 1.7.0 | BSD-3-Clause | known vulnerabilities in the code paths the repo's modules use. A finding in the standard library means a Go toolchain bump. |
| gitleaks | 8.30.1 | MIT | secrets, with matches redacted: a pull request's commits in CI, the working tree locally |

## Developing go-quality

go-quality checks itself with its own scripts: `./test.sh`, `./quality.sh`, `./scan.sh` and `./mutation.sh` at the root run `scripts/` on this repo, and CI calls the reusable workflows by local path. The tools are pinned by `go.mod`'s tool directives. `ratchet mutation` reads gremlins' JSON report at `schema_version` 1 and refuses any other, so a gremlins bump that changes the report's meaning fails until `internal/gremlins` follows it.

- Use testify. `scripts/` is tested with bats (`tests/`, run by `./test.sh` through `goquality.env`), with a pinned bats-core that `tests/bats.sh` fetches into the cache.
- Do a negative run of every non-trivial test or check: break the code, and watch it fail.
- Synchronise on events, locks or channels, never on timing.
