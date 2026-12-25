#!/usr/bin/env bats
# scripts/test.sh on a scratch module: it fails when lint, go vet, a Go test
# or GOQUALITY_TEST_EXTRA does. It runs from a copy of scripts/ whose
# lint.sh is a stub, which records that it ran: lint.sh's own tests are
# lint.bats.

setup() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  gq="${BATS_TEST_TMPDIR}/go-quality"
  mkdir -p "${gq}/scripts"
  cp "${GQ}/scripts/lib.sh" "${GQ}/scripts/test.sh" "${gq}/scripts/"
  export STUB_STATE="${BATS_TEST_TMPDIR}/stub"
  mkdir -p "${STUB_STATE}"
  printf '#!/usr/bin/env bash\necho lint >> "${STUB_STATE}/ran"\nexit "${STUB_LINT_EXIT:-0}"\n' > "${gq}/scripts/lint.sh"

  repo="${BATS_TEST_TMPDIR}/repo"
  mkdir -p "${repo}"
  printf 'module example.com/widget\n\ngo 1.21\n' > "${repo}/go.mod"
  printf 'package widget\n\nfunc F() int { return 1 }\n' > "${repo}/widget.go"
  test_file 'if F() != 1 { t.Fatal("F") }'
  printf '#!/usr/bin/env bash\necho extra >> "${STUB_STATE}/ran"\nexit "${STUB_EXTRA_EXIT:-0}"\n' > "${repo}/extra.sh"
  printf 'GOQUALITY_TEST_EXTRA=extra.sh\n' > "${repo}/goquality.env"
  cd "${repo}"
}

test_file() { # test_file BODY: widget_test.go's TestF
  printf 'package widget\n\nimport "testing"\n\nfunc TestF(t *testing.T) {\n\t%s\n}\n' "$1" > "${repo}/widget_test.go"
}

ran() {
  cat "${STUB_STATE}/ran" 2> /dev/null || true
}

@test "test.sh passes a clean repo, after lint and before GOQUALITY_TEST_EXTRA" {
  run bash "${gq}/scripts/test.sh" -v
  echo "${output}"
  [[ "${status}" -eq 0 ]]
  [[ "$(ran)" == $'lint\nextra' ]]
  # Its arguments go to go test.
  [[ "${output}" == *"--- PASS: TestF"* ]]
}

@test "test.sh fails when lint does, before the tests" {
  export STUB_LINT_EXIT=1
  run bash "${gq}/scripts/test.sh"
  [[ "${status}" -eq 1 ]]
  [[ "$(ran)" == lint ]]
}

@test "test.sh fails on a go vet finding that go test's own vet checks miss" {
  # unreachable is in go vet's default set, not in go test's.
  printf 'package widget\n\nfunc G() int {\n\treturn 1\n\tpanic("never")\n}\n' > "${repo}/vet.go"
  run go test ./...
  [[ "${status}" -eq 0 ]]

  run bash "${gq}/scripts/test.sh"
  echo "${output}"
  [[ "${status}" -ne 0 ]]
  [[ "${output}" == *"unreachable code"* ]]
  [[ "$(ran)" == lint ]]
}

@test "test.sh fails on a failing test" {
  test_file 't.Fatal("planted")'
  run bash "${gq}/scripts/test.sh"
  echo "${output}"
  [[ "${status}" -ne 0 ]]
  [[ "${output}" == *"planted"* ]]
  [[ "$(ran)" == lint ]]
}

@test "test.sh fails when GOQUALITY_TEST_EXTRA does" {
  export STUB_EXTRA_EXIT=3
  run bash "${gq}/scripts/test.sh"
  [[ "${status}" -eq 3 ]]
  [[ "$(ran)" == $'lint\nextra' ]]
}

@test "test.sh checks each GOQUALITY_MODULES module, and refuses one with no go.mod" {
  mkdir -p "${repo}/sub"
  printf 'module example.com/sub\n\ngo 1.21\n' > "${repo}/sub/go.mod"
  printf 'package sub\n\nimport "testing"\n\nfunc TestSub(t *testing.T) { t.Fatal("in sub") }\n' > "${repo}/sub/sub_test.go"
  printf 'GOQUALITY_MODULES=sub\n' > "${repo}/goquality.env"
  run bash "${gq}/scripts/test.sh"
  [[ "${status}" -ne 0 ]]
  [[ "${output}" == *"in sub"* ]]

  printf 'GOQUALITY_MODULES="sub mistyped"\n' > "${repo}/goquality.env"
  : > "${STUB_STATE}/ran"
  run bash "${gq}/scripts/test.sh"
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == "goquality.env: GOQUALITY_MODULES names mistyped, which has no go.mod" ]]
  [[ -z "$(ran)" ]]
}

@test "GOQUALITY_TEST_TIMEOUT is test.sh's go test -timeout, and a -timeout argument wins" {
  printf 'package widget\n\nimport (\n\t"testing"\n\t"time"\n)\n\nfunc TestSlow(t *testing.T) { time.Sleep(2 * time.Second) }\n' > slow_test.go
  printf 'GOQUALITY_TEST_TIMEOUT=1s\n' >> goquality.env
  run bash "${gq}/scripts/test.sh"
  echo "${output}"
  [[ "${status}" -ne 0 ]]
  [[ "${output}" == *"panic: test timed out after 1s"* ]]

  run bash "${gq}/scripts/test.sh" -timeout=60s
  echo "${output}"
  [[ "${status}" -eq 0 ]]
}
