# go-quality

Shared quality tooling for the lowaa Go repos: pinned linters, coverage and mutation ratchets, security scans, and reusable CI. Each repo pins one version of it in `tools/go.mod`. A fix lands here once, and reaches a repo when its pin moves.

It started as go-statechart's `tools/`.

## Putting a repo on it

```sh
scripts/adopt.sh ../go-db v0.1.0     # copies template/ in, pinned to the release
cd ../go-db
./test.sh                            # lint, vet, tests
./quality.sh --rebaseline            # start the coverage baseline
./mutation.sh --rebaseline           # start the mutation baseline, once mutation_baseline/packages.txt lists a package
```

Run `adopt.sh` on a clean tree and review the diff. It overwrites go-quality's files (the entrypoints, the pin, Dependabot). A workflow that already exists keeps the repo's contents, since that is where a repo sets the reusable workflows' inputs (`timeout-minutes`, say): only its go-quality pin moves, and `adopt.sh` prints how it differs from the template, so a change go-quality makes there can be taken by hand. Rerun it with a new version to move a repo to that release. A repo then carries:

| Path | |
|---|---|
| `test.sh`, `quality.sh`, `mutation.sh`, `scan.sh` | The entrypoints, each one line through `tools/goquality.sh`. CI runs the same ones. |
| `health.sh` | The health report, for audits: report-only, and not run in CI. |
| `tools/go.mod`, `tools/go.sum`, `tools/goquality.sh` | The pin. `goquality.sh` finds the pinned go-quality in the module cache and runs its script. |
| `goquality.env` | Optional settings, below. |
| `quality_baseline/coverage.txt`, `mutation_baseline/` | The repo's own baselines. |
| `.github/workflows/{ci,codeql,mutation}.yml` | Callers of go-quality's reusable workflows, pinned by SHA. The repo's to edit; `adopt.sh` moves only the pin. |
| `.github/dependabot.yml` | Weekly grouped updates, with a two-week cooldown for third-party ones. In `tools/` it moves only the go-quality pin. |
| `CONTRIBUTING.md`, `CLAUDE.md` | Seeded when the repo has none. |

The scripts need bash, GNU coreutils, util-linux (`setsid`), procps (`ps`, `pkill`) and docker (shellcheck runs from its pinned image), as on Linux and in CI. The first run builds the pinned tools into `~/.cache/go-quality/`, which takes a few minutes.

### Moving a repo onto go-quality

A repo that already has its own tooling (go-statechart's `tools/`) removes it first, as `adopt.sh` refuses to run while `tools/` holds anything but the pin:

- `tools/` apart from `go.mod` and `go.sum`: the old CLI, scripts, `revive.toml` and `tools/quality_baseline/`. The tools module has no code any more, so it has no baseline.
- `staticcheck.conf`: go-quality passes the checks on the command line, which overrides any config file.
- `.github/actions/setup/`: the reusable workflows set up Go themselves.
- Code scanning keeps alerts under the old SARIF categories (go-statechart's `govulncheck-go-fsm`, from its former name, and `govulncheck-tools`). go-quality uploads under `govulncheck` and `gitleaks`, so delete the old categories' alerts once the new ones appear.

Then run `adopt.sh`, and move any repo-specific setting into `goquality.env`.

### Settings: `goquality.env`

Sourced by the scripts, if the repo has one:

| Variable | Default | |
|---|---|---|
| `GOQUALITY_MODULES` | none | Nested modules to check too, space separated, relative to the root. Each needs a `go.mod`, and has its own `quality_baseline/` and `mutation_baseline/`. The uploaded govulncheck report covers only the root module. |
| `GOQUALITY_COVERAGE_EXCLUDE` | none | Extended regexp of import paths left out of coverage, e.g. `/prototypes(/\|$)`. |
| `GOQUALITY_TEST_TIMEOUT` | go's, 10m | `go test -timeout` for `test.sh` and `quality.sh`, e.g. `30m`: the limit on each test binary's run. A `-timeout` given to `test.sh` wins. On a go-quality release older than this setting, `export GOFLAGS=-timeout=30m` here does the same. |
| `GOQUALITY_NEW_PACKAGES` | `warn` | What `quality.sh` and `mutation.sh` do, in a check, with a package at or above 80% that has no baseline entry yet: `warn` names it after the table, `fail` fails the check until a `--prune` records it. |
| `GOQUALITY_TEST_EXTRA` | none | A script, relative to the root, that `test.sh` runs after the Go tests: a repo's other tests, such as an e2e suite. It runs in full even when `test.sh` is given `go test` arguments such as `-run`. |
| `GOQUALITY_SCAN_FAIL_ON_FINDINGS` | 0 | `1` makes `scan.sh` fail on any finding ("Security scans"). |
| `GOQUALITY_HEALTH_COMMANDS` | none | The repo's own health collectors, space separated scripts relative to the root ("Health report"). |
| `GOQUALITY_HEALTH_WINDOW_DAYS` | 90 | The health report's churn window. |
| `GOQUALITY_HEALTH_DUPL_THRESHOLD` | 75 | dupl's smallest clone, in syntax nodes (about 15 lines of Go). |
| `GOQUALITY_DOC_EXEMPT` | none | Extended regexp of import paths ST1000 skips, beyond `internal/`, commands and packages whose name ends in `test` (which, by name alone, includes one called `latest`). |

Mutation tuning goes in `goquality.env` too, so CI gets it: `MUTATION_TIMEOUT_COEFFICIENT` (default 10), `MUTATION_WORKERS` (default up to 4), `MUTATION_PACKAGE_TIMEOUT` (seconds, default 1500) and `MUTATION_TEST_MEMORY` (each mutant's memory limit, default `2G`; **raise it if the repo's build or tests need more**, see "Mutation testing"). The CI job's own limit is the `timeout-minutes` input of `reusable-mutation.yml` (default 120), set in the repo's `mutation.yml`.

### Changing go-quality and a repo together

Point the repo at a local checkout: `GOQUALITY_DIR=../go-quality ./test.sh`. With `GOQUALITY_GOWORK=<path to a go.work>` the scripts use that workspace instead of checking each module alone, e.g. to lint a library against a sibling's unreleased change. CI sets neither.

### Releasing

Tag `vX.Y.Z` on main. Before v1, a minor release may add a check or bump a tool that reports new findings: say so in the release notes, and each repo fixes them in the Dependabot pull request that brings it.

A release that raises `go.mod`'s `go` line (keep `template/tools/go.mod.tmpl`'s the same) raises it in each repo's `tools/go.mod` too. CI's setup-go installs the version in the repo's root `go.mod` and sets `GOTOOLCHAIN=local`, so a repo on an older Go fails until its root `go` line is raised in the same pull request. Say so in the release notes.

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
- **A new package** at or above 80% passes, and the run names it after the table: until a `--prune` records it, only the 80% floor holds it. `GOQUALITY_NEW_PACKAGES=fail` fails the check instead.
- **After an improvement,** run `./quality.sh --prune`. It raises entries that improved, adds new packages that reach 80%, and drops packages whose source is gone. It never lowers anything.
- **`./quality.sh --rebaseline`** accepts the current numbers, whatever they are. Only do it deliberately, alone in its commit, with the commit message saying why.

## Mutation testing: `mutation.sh`

gremlins (v0.9.2, Apache-2.0) changes the code one way at a time (`<` to `<=`, `+` to `-`, ...) and runs the package's tests. A mutant the tests don't notice is a **survivor**: a line the tests run but don't check. The run lists each survivor as `file:line:column TYPE`.

- **When it runs:** weekly on `main`, by the repo's `mutation` workflow, never before or on a pull request. That run reports a fallen score on its own, and it is fixed in its own change. Run it by hand only for work on mutation testing itself, such as starting a repo's baseline, strengthening tests after a fallen score, or changing the mutators.
- **When it fails:** GitHub mails only whoever last edited the cron line. Set `report-issue: true` in the repo's `mutation.yml`, and give the calling job `permissions: { contents: read, issues: write }`, and a failing run opens an issue ("The weekly mutation run is failing"). While it keeps failing, each run comments on that issue, and the first to pass closes it. A run that hits `timeout-minutes` counts as failing. Only full runs on the default branch report, not a manual run of some packages or on another branch. It is off by default.
- **Score** is caught / (caught + survived). KILLED, TIMED OUT (the whole command, including compilation) and RUN TIMED OUT (the test binary's `-timeout`) count as caught, and so does a mutant that went over the memory limit (ERRORED, with the reason `memory_limit`). LIVED counts as survived.
- **Excluded mutants** are NOT COVERED, NOT VIABLE, ERRORED for any reason but the memory limit, FLAKY and SKIPPED. The report lists the number of these ERRORED mutants per package. FLAKY requires `--confirm-kills`, which the wrapper leaves off.
- **A failed gremlins run** stops the check and prints its log. This includes runs that attempt mutants but get no KILLED or LIVED verdict, even if all time out or go over the memory limit (the run then names the limit). An empty report also fails the check.
- **Mutators** are pinned, so a gremlins upgrade can't change them: ARITHMETIC_BASE, CONDITIONALS_BOUNDARY, CONDITIONALS_NEGATION, INCREMENT_DECREMENT, INVERT_NEGATIVES, INVERT_ASSIGNMENTS (`+=` to `-=`), INVERT_BWASSIGN (`&=` to `|=`), INVERT_LOGICAL (`&&` to `||`) and REMOVE_SELF_ASSIGNMENTS (`+=` to `=`). INVERT_BITWISE and INVERT_LOOPCTRL are off, as gremlins has them by default.
- **An INVERT_LOGICAL survivor** usually means the tests never make one operand alone decide the condition. For `a == "" || b == ""`, test each one empty with the other set, and assert which error came back: a later check may fail the same way.
- **Suppression** applies to a specific mutant with a reason. For example, `//nomutant:arithmetic-base a is always zero here` at the end of a line marks its arithmetic mutations SKIPPED. See the [gremlins directive](https://gremlins.dev/latest/usage/nomutant-directive/).
- **Regresses when** a package is more than 2 points below its baseline, a new package is under 80%, or a package that was run, and is in the baseline, has no mutants the tests decided (all of them in code no test covers). `--prune` and `--rebaseline` work as in `quality.sh`. A baseline package left out of a run (`--packages`) is left alone, unless its source is gone, when `--prune` drops it.
- **Modules:** the root and each `GOQUALITY_MODULES` one, each with its own `mutation_baseline/packages.txt` and `score.txt`. A module with neither is skipped. One whose `packages.txt` is missing or lists nothing, while its `score.txt` has entries, fails the run (exit 2): a lost list would otherwise switch its ratchet off.
- **What it leaves out:** after each module's table, the run names its packages with tests that `packages.txt` doesn't list, and the packages scored with no baseline entry yet (`GOQUALITY_NEW_PACKAGES`, as for coverage). `health.md` names the packages with a coverage score and no mutation score.
- **Packages are directories,** relative to the module root in `packages.txt` (`./engine`), and to the repo root in `--packages` (`./nested/engine`, which goes to the innermost module holding it), not patterns: gremlins mutates a whole directory tree, so a subpackage's mutants would come out "not covered" and silently drop out of its parent's score.
- **Adding a package:** add it to `mutation_baseline/packages.txt` with its first tests, and the weekly run scores it. Record its baseline in a change about mutation testing: `./mutation.sh --rebaseline --packages=<it>`, or `--prune` when it reaches 80%.
- **Process cleanup.** gremlins kills the whole process group when a mutant times out. A test can still start a separate group, so `mutation.sh` runs gremlins in its own session and kills any processes left there on completion, error, SIGHUP, SIGINT or SIGTERM. A process that creates its own session escapes that cleanup. Even then, it cannot hold a caller's lock (`flock LOCK ./mutation.sh`). The wrapper redirects stdin from `/dev/null`, sends output to the log and closes all other inherited file descriptors.
- **Tuning.** gremlins scales each package's test time by `MUTATION_TIMEOUT_COEFFICIENT` (default 10), with a minimum of one second before scaling and a separate build allowance. `MUTATION_PACKAGE_TIMEOUT` limits the entire gremlins invocation (default 1500 seconds). `MUTATION_WORKERS` defaults to at most 4.
- **Memory limit.** A mutant can make a loop allocate without end, and take the machine down within its timeout. gremlins measures the memory of each mutant's whole process group (`go test`, the compiler, the linker and the test binary) a few times a second, and ends a mutant that is over `MUTATION_TEST_MEMORY` (default `2G`; a whole number of bytes, or of MiB or GiB with `M` or `G`; `0` for no limit). It counts as caught, and the run says how many there were in each package.
  - A repo whose build or tests need more than 2 GB without any mutant must raise it in `goquality.env`: otherwise its mutants all look caught. When more than half of a package's scored mutants went over the limit, the run fails (exit 2), in `--prune` and `--rebaseline` too, and names the variable. If those mutants really do allocate without end, mark them `//nomutant`.
- **A go-quality release that adds mutators** can lower a repo's scores once its pin moves, and its next weekly run reports that. Before releasing one, try it on a repo with `GOQUALITY_DIR=../go-quality ./mutation.sh`. Add a test for each new survivor, or suppress an equivalent mutant with its reason. Rebaseline only what is left, alone in its commit.

## Security scans: `scan.sh`

`scan.sh` is report-only by default: a finding doesn't fail it; only a scanner that breaks does. In CI the SARIF is uploaded to GitHub code scanning, beside CodeQL's. Only the root module's govulncheck report is uploaded, not those of `GOQUALITY_MODULES`.

**To fail on findings,** for a repo without code scanning, or one that wants a gate, set `GOQUALITY_SCAN_FAIL_ON_FINDINGS=1` in `goquality.env`. `scan.sh` then deletes the `*.sarif` files an earlier run left in the report directory, scans, and ends with `sarif check` (`cmd/sarif`). That prints each finding of every report, nested modules' included, and exits 1 if there are any, or 2 if a report can't be read. CI still uploads the reports. Any result counts, whatever its level: govulncheck also lists, as warnings and notes, vulnerabilities in dependencies whose vulnerable code the repo doesn't call.

A repo that adds reports of its own to the directory after `scan.sh` can check them all the same way: `GOWORK=off go -C tools run github.com/lowaa/go-quality/cmd/sarif check <absolute path of the directory>`.

govulncheck can list one call stack more than once in a finding, and code scanning rejects a SARIF file with a repeated stack. `scan.sh` drops the repeats (`cmd/sarif`) before it writes the report, so a local run writes what CI uploads.

| Tool | Version | License | Scans |
|---|---|---|---|
| govulncheck | 1.7.0 | BSD-3-Clause | known vulnerabilities in the code paths the repo's modules use. A finding in the standard library means a Go toolchain bump. |
| gitleaks | 8.30.1 | MIT | secrets, with matches redacted: a pull request's commits in CI, the working tree locally |

## Health report: `health.sh`

Measured evidence of what makes the code harder to maintain, for a periodic audit, by a person or an agent, to read. **Report-only:** a finding never fails it, and it is no gate. A collector that breaks is listed in the report's `errors`, its section is partial, and `health.sh` exits 1 once the report is written; bad arguments exit 2.

```sh
./health.sh                          # health-report/health.json and health.md; the directory ignores itself
./health.sh --out DIR --window-days 30
```

It runs nothing slow: no tests, no mutation testing. Its tools, beside lint's staticcheck and gocognit:

| Tool | Version | License | |
|---|---|---|---|
| deadcode | golang.org/x/tools v0.54.0 | BSD-3-Clause | unreachable functions |
| dupl | 1.1.0 | MIT | upstream, tagged again in 2026; golangci's fork has no releases |

What it measures:

| Section | From |
|---|---|
| Dead code | `deadcode -test`: functions unreachable from any `main` or test. staticcheck's U1000, which lint already fails on, so it finds something only in a repo whose lint is failing. |
| Duplication | dupl, over each module's non-test, non-generated Go files, clones of at least `GOQUALITY_HEALTH_DUPL_THRESHOLD` syntax nodes. |
| Complexity | gocognit's score for every non-test function that scores above 0, not only those over the lint limit. |
| Test strength | Each package's coverage and mutation score from `quality_baseline/coverage.txt` and `mutation_baseline/score.txt`, with when each was last committed (`uncommitted` when the working tree's copy differs). Ratcheted values, which `--prune` only raises: a score is at most what was last measured. |
| Churn | `git log` over the window, merges left out, per file still in the tree: commits, lines added and deleted, and the number of authors (never who). A rename is a delete and an add. |
| Hotspots | Files that change often and are complex: commits in the window × the file's total complexity. |
| Change coupling | Pairs of files that share at least 3 commits, in at least half the commits of the less-changed one. Commits touching more than 30 files are left out, as a reformat couples everything. |
| Weak tests | Go files that changed in the window whose package's weaker score is under 80% (a score not measured is left out; neither measured counts as 0): commits × (100 − that score) / 100. |

`health.md` is the summary: the top hotspots, the weakest-tested hot code, the packages with a coverage score and no mutation score, dead code, duplicates, the most complex functions, change coupling and test strength. `health.json` has every list in full.

### `health.json`, schema 1

`schema_version` changes when a field is removed or changes meaning; fields may be added within a version. Every list is present, `[]` when empty; files are relative to the repo root with `/`; scores are percentages, `null` when not measured.

| Field | |
|---|---|
| `schema_version`, `generated_at`, `head`, `window_days` | 1; RFC 3339 time; the commit reported on; the churn window |
| `errors` | strings: the collectors that broke |
| `test_sources` | `{kind: coverage\|mutation, file, updated}`: `updated` is the baseline's last commit time, `uncommitted` or `unknown` |
| `test_strength` | `{module, package, coverage, mutation}`, `package` as the baselines name it (`./dir`, `.`), `module` the module's directory (`.`) |
| `hotspots` | `{file, commits, complexity, score}`, highest score first |
| `weak_tests` | `{file, module, package, commits, coverage, mutation, score}`, highest score first |
| `dead_code` | `{file, line, symbol, message, tool}` |
| `duplication` | `{tool, clones: [{file, line, end_line}], lines}`, the longest first |
| `complexity` | `{file, line, name, complexity, tool}`, the most complex first |
| `churn` | `{file, commits, lines_added, lines_deleted, authors}`, most commits first |
| `coupling` | `{a, b, shared_commits, degree}`: `degree` is shared / the fewer commits of the two, 0 to 1 |
| `other` | `{file, line, end_line, message, score, tool}`: a repo command's findings of kind `other` |

### A repo's own collectors

For code go-quality doesn't read (a TypeScript frontend, say), a repo names scripts in `GOQUALITY_HEALTH_COMMANDS`. Each runs from the repo root with bash, and prints one JSON object on stdout; a non-zero exit is a broken collector:

```json
{"tool": "knip", "findings": [
  {"kind": "dead_code", "file": "web/src/util.ts", "line": 12, "symbol": "formatDate", "message": "unused export"},
  {"kind": "duplication", "file": "web/src/a.ts", "line": 3, "end_line": 30, "related": [{"file": "web/src/b.ts", "line": 8, "end_line": 35}]},
  {"kind": "complexity", "file": "web/src/form.ts", "line": 40, "symbol": "validate", "score": 23},
  {"kind": "other", "file": "web/package.json", "message": "unused dependency left-pad"}
]}
```

- `kind` is `dead_code`, `duplication`, `complexity` or `other`, and the finding joins that section, under the command's `tool`. A `complexity` finding's whole-number `score` adds to its file's complexity, so the file can be a hotspot.
- `file` is relative to the repo root; `line`, `end_line`, `symbol`, `message`, `score` and `related` are optional. An unknown field or kind, a file outside the repo, or anything after the object is a broken collector, not a guess.

## Developing go-quality

go-quality checks itself with its own scripts: `./test.sh`, `./quality.sh`, `./scan.sh`, `./mutation.sh` and `./health.sh` at the root run `scripts/` on this repo, and CI calls the reusable workflows by local path. The tools are pinned by `go.mod`'s tool directives. `ratchet mutation` reads gremlins' JSON report at `schema_version` 1 and refuses any other, so a gremlins bump that changes the report's meaning fails until `internal/gremlins` follows it.

- Use testify. `scripts/` is tested with bats (`tests/`, run by `./test.sh` through `goquality.env`), with a pinned bats-core that `tests/bats.sh` fetches into the cache.
- Do a negative run of every non-trivial test or check: break the code, and watch it fail.
- Synchronise on events, locks or channels, never on timing.
