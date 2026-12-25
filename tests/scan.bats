#!/usr/bin/env bats
# scripts/scan.sh, sourced from a scratch module. Its govulncheck step, with
# a stub govulncheck that writes a recorded report: what it publishes is
# what code scanning's upload accepts. jq checks the reports, independently
# of the Go that wrote them. Its gitleaks step, with a stub gitleaks that
# records its arguments: a match is redacted, and a base that isn't a commit
# is refused, as gitleaks would report it clean.

setup_file() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  export TOOLS_BIN="${BATS_FILE_TMPDIR}/bin"
  (cd "${GQ}" && GOWORK=off go build -o "${TOOLS_BIN}/" ./cmd/sarif)
  # main's tools_build finds them there.
  export GOQUALITY_TOOLS_DIR="${TOOLS_BIN}"
  touch "${TOOLS_BIN}/.built"
}

setup() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  # govulncheck v1.7.0's report on go-server-kit, cut to one advisory whose
  # result has each of its five call stacks twice.
  recorded="${BATS_TEST_DIRNAME}/testdata/govulncheck-duplicate-stacks.sarif"
  mod="${BATS_TEST_TMPDIR}/widget"
  mkdir -p "${mod}"
  printf 'module example.com/widget\n\ngo 1.21\n' > "${mod}/go.mod"
  cd "${mod}"
  # shellcheck source=../scripts/scan.sh
  . "${GQ}/scripts/scan.sh"
  SCAN_REPORT_DIR="${BATS_TEST_TMPDIR}/reports"
  mkdir -p "${SCAN_REPORT_DIR}"
  report="${SCAN_REPORT_DIR}/govulncheck-root.sarif"
}

govulncheck_writes() { # govulncheck_writes FILE [EXIT_CODE]
  printf '#!/usr/bin/env bash\ncat "%s"\nexit %s\n' "$1" "${2:-0}" > "${TOOLS_BIN}/govulncheck"
  chmod +x "${TOOLS_BIN}/govulncheck"
}

@test "the recorded report has duplicate stacks, which code scanning rejects" {
  run jq -e '[.runs[].results[].stacks | length != (unique | length)] | any' "${recorded}"
  [[ "${status}" -eq 0 ]]
}

@test "scan_go publishes each result's stacks once, keeping every distinct stack" {
  govulncheck_writes "${recorded}"

  run scan_go "${mod}" root
  [[ "${status}" -eq 0 ]]
  [[ "${output}" == "sarif: dropped 5 duplicate items" ]]

  # Unique stacks, as the SARIF schema's uniqueItems requires.
  run jq -e '[.runs[].results[].stacks | length == (unique | length)] | all' "${report}"
  [[ "${status}" -eq 0 ]]
  # The same distinct stacks, results and rules as govulncheck wrote.
  distinct='[.runs[] | .tool.driver.rules, (.results[] | .ruleId, (.stacks | unique), .codeFlows)]'
  [[ "$(jq -S "${distinct}" "${report}")" == "$(jq -S "${distinct}" "${recorded}")" ]]
  [[ ! -e "${report}.tmp" ]]
}

@test "scan_go keeps stacks that differ only below their message" {
  # The recorded stacks each have their own message; govulncheck names a
  # stack by its vulnerable function, so two paths to one function share it.
  jq '.runs[0].results[0].stacks |= . + [.[0] | .frames[0].location.physicalLocation.region.startLine += 1]' \
    "${recorded}" > "${BATS_TEST_TMPDIR}/same-message.sarif"
  govulncheck_writes "${BATS_TEST_TMPDIR}/same-message.sarif"

  run scan_go "${mod}" root
  [[ "${status}" -eq 0 ]]
  [[ "$(jq '.runs[0].results[0].stacks | length' "${report}")" -eq 6 ]]
}

@test "scan_go leaves no report when govulncheck fails" {
  govulncheck_writes "${recorded}" 1

  run scan_go "${mod}" root
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *"scan.sh: govulncheck or its report's clean-up failed in root"* ]]
  [[ ! -e "${report}" && ! -e "${report}.tmp" ]]
}

@test "scan_go leaves no report when govulncheck's isn't SARIF" {
  printf 'not json\n' > "${BATS_TEST_TMPDIR}/broken"
  govulncheck_writes "${BATS_TEST_TMPDIR}/broken"

  run scan_go "${mod}" root
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *"sarif: reading SARIF"* ]]
  [[ "${output}" == *"scan.sh: govulncheck or its report's clean-up failed in root"* ]]
  [[ ! -e "${report}" && ! -e "${report}.tmp" ]]
}

@test "scan_go runs govulncheck with the module's toolchain first on PATH" {
  printf '#!/usr/bin/env bash\necho "${PATH%%%%:*}" >&2\ncat "%s"\n' "${recorded}" > "${TOOLS_BIN}/govulncheck"
  chmod +x "${TOOLS_BIN}/govulncheck"

  run scan_go "${mod}" root
  [[ "${status}" -eq 0 ]]
  [[ "${lines[0]}" == "$(cd "${mod}" && GOTOOLCHAIN=auto go env GOROOT)/bin" ]]
}

# gitleaks_records: a stub gitleaks that writes its arguments, one a line,
# to ${gitleaks_args}.
gitleaks_records() {
  gitleaks_args="${BATS_TEST_TMPDIR}/gitleaks-args"
  printf '#!/usr/bin/env bash\nprintf "%%s\\n" "$@" > "%s"\n' "${gitleaks_args}" > "${TOOLS_BIN}/gitleaks"
  chmod +x "${TOOLS_BIN}/gitleaks"
}

commit() { # commit: a commit in the scratch module's repo, its sha printed
  git -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m test
  git rev-parse HEAD
}

@test "scan_secrets scans the working tree, redacted, with no base" {
  gitleaks_records
  base=""

  run scan_secrets
  [[ "${status}" -eq 0 ]]
  [[ "$(head -1 "${gitleaks_args}")" == dir ]]
  grep -Fx -- --redact "${gitleaks_args}"
  grep -Fx -- "${SCAN_REPORT_DIR}/gitleaks.sarif" "${gitleaks_args}"
}

@test "scan_secrets scans the commits since the base, redacted" {
  gitleaks_records
  git init -q
  base="$(commit)"
  commit > /dev/null

  run scan_secrets
  [[ "${status}" -eq 0 ]]
  [[ "$(head -1 "${gitleaks_args}")" == git ]]
  grep -Fx -- --redact "${gitleaks_args}"
  grep -Fx -A1 -- --log-opts "${gitleaks_args}" | grep -Fx -- "${base}..HEAD"
}

@test "scan_secrets refuses a base that isn't a commit, without running gitleaks" {
  gitleaks_records
  git init -q
  commit > /dev/null
  base=1234567890abcdef1234567890abcdef12345678

  run scan_secrets
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == "scan.sh: SCAN_BASE_REF ${base} is not a commit here" ]]
  [[ ! -e "${gitleaks_args}" ]]
}

@test "scan.sh treats an all-zero SCAN_BASE_REF, a new branch's push, as no base" {
  gitleaks_records
  govulncheck_writes "${recorded}"
  git init -q
  commit > /dev/null
  export SCAN_BASE_REF=0000000000000000000000000000000000000000

  run main
  echo "${output}"
  [[ "${status}" -eq 0 ]]
  [[ "$(head -1 "${gitleaks_args}")" == dir ]]
  [[ -s "${report}" ]]
}

# The tests below run scan.sh itself on the scratch module, with its settings
# in goquality.env, as a repo does.
scan_repo() { # scan_repo [GOQUALITY_ENV_LINE]
  printf '%s\n' "${1:-}" > "${mod}/goquality.env"
  SCAN_REPORT_DIR="${SCAN_REPORT_DIR}" run bash "${GQ}/scripts/scan.sh"
  echo "${output}"
}

# gitleaks_writes: a stub gitleaks that writes FILE as its report.
gitleaks_writes() { # gitleaks_writes FILE [EXIT_CODE]
  cat > "${TOOLS_BIN}/gitleaks" << STUB
#!/usr/bin/env bash
while [[ "\$1" != --report-path ]]; do shift; done
cat "$1" > "\$2"
exit ${2:-0}
STUB
  chmod +x "${TOOLS_BIN}/gitleaks"
}

# reports_without_results: ${clean}, the recorded report with no results.
reports_without_results() {
  clean="${BATS_TEST_TMPDIR}/clean.sarif"
  jq '.runs[].results = []' "${recorded}" > "${clean}"
}

@test "scan.sh passes with findings, and leaves other reports alone, by default" {
  reports_without_results
  govulncheck_writes "${recorded}"
  gitleaks_writes "${clean}"
  cp "${recorded}" "${SCAN_REPORT_DIR}/earlier.sarif"

  for setting in "" GOQUALITY_SCAN_FAIL_ON_FINDINGS= GOQUALITY_SCAN_FAIL_ON_FINDINGS=0; do
    scan_repo "${setting}"
    [[ "${status}" -eq 0 ]]
    [[ "${output}" != *GO-2026-7038* ]]
    [[ -s "${report}" ]]
    [[ -e "${SCAN_REPORT_DIR}/earlier.sarif" ]]
  done
}

@test "scan.sh fails on a govulncheck finding with GOQUALITY_SCAN_FAIL_ON_FINDINGS=1" {
  reports_without_results
  govulncheck_writes "${recorded}"
  gitleaks_writes "${clean}"

  scan_repo GOQUALITY_SCAN_FAIL_ON_FINDINGS=1
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *"govulncheck-root.sarif: govulncheck GO-2026-7038 [error] go.mod:1: Your code calls vulnerable functions"* ]]
  # CI uploads them after the failure.
  [[ -s "${report}" && -s "${SCAN_REPORT_DIR}/gitleaks.sarif" ]]
}

@test "scan.sh fails on a gitleaks finding with GOQUALITY_SCAN_FAIL_ON_FINDINGS=1" {
  reports_without_results
  govulncheck_writes "${clean}"
  gitleaks_writes "${recorded}"

  scan_repo GOQUALITY_SCAN_FAIL_ON_FINDINGS=1
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *"gitleaks.sarif: "*"GO-2026-7038"* ]]
}

@test "scan.sh passes reports with no results, whatever an earlier run left, with GOQUALITY_SCAN_FAIL_ON_FINDINGS=1" {
  reports_without_results
  govulncheck_writes "${clean}"
  gitleaks_writes "${clean}"
  cp "${recorded}" "${SCAN_REPORT_DIR}/govulncheck-gone.sarif"

  scan_repo GOQUALITY_SCAN_FAIL_ON_FINDINGS=1
  [[ "${status}" -eq 0 ]]
  [[ "${output}" == *"sarif: no findings in ${SCAN_REPORT_DIR}"* ]]
  [[ ! -e "${SCAN_REPORT_DIR}/govulncheck-gone.sarif" ]]
}

@test "scan.sh refuses a GOQUALITY_SCAN_FAIL_ON_FINDINGS it doesn't know, before scanning" {
  reports_without_results
  govulncheck_writes "${clean}"
  gitleaks_writes "${clean}"

  scan_repo GOQUALITY_SCAN_FAIL_ON_FINDINGS=true
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == "scan.sh: GOQUALITY_SCAN_FAIL_ON_FINDINGS is true, not 0 or 1" ]]
  [[ ! -e "${report}" ]]
}

@test "scan.sh fails, and leaves no gitleaks report, when gitleaks breaks part way" {
  reports_without_results
  govulncheck_writes "${clean}"
  gitleaks_writes "${clean}" 1

  scan_repo
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *"scan.sh: gitleaks failed"* ]]
  [[ ! -e "${SCAN_REPORT_DIR}/gitleaks.sarif" ]]
}
