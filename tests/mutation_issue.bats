#!/usr/bin/env bats
# scripts/mutation_issue.sh: the one issue it opens, comments on and closes,
# with a stub gh (testdata/gh-issues).

setup() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  mkdir "${BATS_TEST_TMPDIR}/path"
  cp "${BATS_TEST_DIRNAME}/testdata/gh-issues" "${BATS_TEST_TMPDIR}/path/gh"
  chmod +x "${BATS_TEST_TMPDIR}/path/gh"
  PATH="${BATS_TEST_TMPDIR}/path:${PATH}"
  export STUB_CALLS="${BATS_TEST_TMPDIR}/calls"
  : > "${STUB_CALLS}"
  export RUN_URL="https://example.test/run/1" GH_REPO="owner/repo"
  title="The weekly mutation run is failing"
}

issue() { bash "${GQ}/scripts/mutation_issue.sh" "$@"; }

# The calls that change something, arguments separated by |.
writes() { tr '\0' '|' < "${STUB_CALLS}" | grep -v '^issue|list|' || true; }

@test "a failure opens the issue, linking the run, when none is open" {
  run issue failure
  [[ "${status}" -eq 0 ]]
  [[ "$(writes)" == "issue|create|--title|${title}|--body|The mutation run failed: ${RUN_URL}"* ]]
  [[ "$(writes | grep -c '^issue|')" -eq 1 ]]
}

@test "a failure comments on the issue when it is already open" {
  export STUB_ISSUES="42 ${title}"
  run issue failure
  [[ "${status}" -eq 0 ]]
  [[ "$(writes)" == "issue|comment|42|--body|The mutation run failed again: ${RUN_URL}|" ]]
}

@test "a run stopped by its time limit is reported as a failure is" {
  run issue cancelled
  [[ "${status}" -eq 0 ]]
  [[ "$(writes)" == "issue|create|--title|${title}|--body|The mutation run was stopped before it finished"*"${RUN_URL}"* ]]
}

@test "a success closes the open issue, linking the run" {
  export STUB_ISSUES="42 ${title}"
  run issue success
  [[ "${status}" -eq 0 ]]
  [[ "$(writes)" == "issue|close|42|--comment|The mutation run passes again: ${RUN_URL}|" ]]
}

@test "a success with no issue open changes nothing" {
  run issue success
  [[ "${status}" -eq 0 ]]
  [[ -s "${STUB_CALLS}" ]]
  [[ -z "$(writes)" ]]
}

@test "only an open issue with exactly the title is its own" {
  export STUB_ISSUES="7 ${title} on arm64
8 Re: ${title}"
  run issue success
  [[ "${status}" -eq 0 ]]
  [[ -z "$(writes)" ]]
  tr '\0' '|' < "${STUB_CALLS}" | grep -F 'issue|list|--state|open|'

  STUB_ISSUES+=$'\n'"9 ${title}"
  run issue success
  [[ "${status}" -eq 0 ]]
  [[ "$(writes)" == "issue|close|9|"* ]]
}

@test "a gh that can't list the issues fails the script, and opens nothing" {
  export STUB_FAIL=list
  run issue failure
  [[ "${status}" -ne 0 ]]
  [[ -z "$(writes)" ]]
}

@test "a gh that can't write the issue fails the script" {
  export STUB_FAIL=create
  run issue failure
  [[ "${status}" -ne 0 ]]
}

@test "it refuses a result it doesn't know, and a missing run or repository, before calling gh" {
  run issue skipped
  [[ "${status}" -eq 2 && "${output}" == "usage: "* ]]
  run issue
  [[ "${status}" -eq 2 && "${output}" == "usage: "* ]]
  RUN_URL="" run issue failure
  [[ "${status}" -eq 2 && "${output}" == "usage: "* ]]
  GH_REPO="" run issue failure
  [[ "${status}" -eq 2 && "${output}" == "usage: "* ]]
  [[ ! -s "${STUB_CALLS}" ]]
}
