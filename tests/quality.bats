#!/usr/bin/env bats
# scripts/quality.sh on a scratch module, with the ratchet built from
# cmd/ratchet: failing tests fail it, a coverage regression exits 1, and a
# GOQUALITY_COVERAGE_EXCLUDE that leaves nothing to measure, while the
# baseline has entries, exits 2.

setup_file() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  export GOQUALITY_TOOLS_DIR="${BATS_FILE_TMPDIR}/tools"
  (cd "${GQ}" && GOWORK=off go build -o "${GOQUALITY_TOOLS_DIR}/" ./cmd/ratchet)
  touch "${GOQUALITY_TOOLS_DIR}/.built"
}

setup() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  repo="${BATS_TEST_TMPDIR}/repo"
  mkdir -p "${repo}"
  printf 'module example.com/widget\n\ngo 1.21\n' > "${repo}/go.mod"
  printf 'package widget\n\n// F is one.\nfunc F() int { return 1 }\n' > "${repo}/widget.go"
  test_file 'if F() != 1 { t.Fatal("F") }'
  cd "${repo}"
}

test_file() { # test_file BODY: widget_test.go's TestF
  printf 'package widget\n\nimport "testing"\n\nfunc TestF(t *testing.T) {\n\t%s\n}\n' "$1" > "${repo}/widget_test.go"
}

@test "quality.sh passes at the baseline" {
  run bash "${GQ}/scripts/quality.sh" --rebaseline
  [[ "${status}" -eq 0 ]]
  grep -q '100.0' quality_baseline/coverage.txt

  run bash "${GQ}/scripts/quality.sh"
  echo "${output}"
  [[ "${status}" -eq 0 ]]
}

@test "quality.sh fails when the tests do, whatever the coverage" {
  test_file 'if F() != 1 { t.Fatal("F") }; t.Fatal("planted")'
  run bash "${GQ}/scripts/quality.sh" --rebaseline
  echo "${output}"
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *"planted"* ]]
  [[ "${output}" == *"quality.sh: root: the tests failed, so coverage means nothing"* ]]
  [[ ! -e quality_baseline/coverage.txt ]]
}

@test "quality.sh exits 1 on a coverage regression" {
  run bash "${GQ}/scripts/quality.sh" --rebaseline
  [[ "${status}" -eq 0 ]]
  # Half the statements are now never run.
  printf 'package widget\n\n// G is two.\nfunc G() int { return 2 }\n' > "${repo}/g.go"

  run bash "${GQ}/scripts/quality.sh"
  echo "${output}"
  [[ "${status}" -eq 1 ]]
  [[ "${lines[-1]}" == "quality.sh: coverage regressed in: root" ]]
}

@test "quality.sh exits 2 when GOQUALITY_COVERAGE_EXCLUDE leaves nothing to measure, but the baseline has entries" {
  run bash "${GQ}/scripts/quality.sh" --rebaseline
  [[ "${status}" -eq 0 ]]
  printf 'GOQUALITY_COVERAGE_EXCLUDE=widget\n' > goquality.env

  run bash "${GQ}/scripts/quality.sh"
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == *"quality.sh: root: no packages to measure, but quality_baseline/coverage.txt has entries"* ]]

  # With no baseline yet, there is nothing to switch off.
  rm -r quality_baseline
  run bash "${GQ}/scripts/quality.sh"
  [[ "${status}" -eq 0 ]]
  [[ "${output}" == *"quality.sh: root: no packages to measure yet"* ]]
}

@test "quality.sh exits 2 on a GOQUALITY_COVERAGE_EXCLUDE that isn't a regexp" {
  printf "GOQUALITY_COVERAGE_EXCLUDE='('\n" > goquality.env
  run bash "${GQ}/scripts/quality.sh"
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == *"GOQUALITY_COVERAGE_EXCLUDE is not a valid extended regexp"* ]]
}
