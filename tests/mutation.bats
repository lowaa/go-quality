#!/usr/bin/env bats
# scripts/mutation.sh: which modules and packages it covers and names, how
# it runs gremlins, and its hold on what it starts, with a stub ratchet that
# records its arguments, and a stub gremlins that leaves a fake test
# binary behind, as gremlins v0.6.0 did when a mutant's tests timed out, and
# as a test that leaves gremlins' process group still can: the test binary,
# which ignores SIGTERM here, is orphaned. The run is under a caller's
# flock, as on a shared machine.

setup() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  export GOQUALITY_TOOLS_DIR="${BATS_TEST_TMPDIR}/tools"
  mkdir -p "${GOQUALITY_TOOLS_DIR}"
  touch "${GOQUALITY_TOOLS_DIR}/.built"
  # The stub ratchet exits 1 for the module RATCHET_REGRESSED names.
  printf '%s\n' '#!/usr/bin/env bash' \
    'printf "%s\n" "$*" >> "${STUB_STATE}/ratchet"' \
    '[[ -z "${RATCHET_REGRESSED:-}" || " $* " != *" --module ${RATCHET_REGRESSED} "* ]]' \
    > "${GOQUALITY_TOOLS_DIR}/ratchet"
  cp "${BATS_TEST_DIRNAME}/testdata/gremlins-orphans" "${GOQUALITY_TOOLS_DIR}/gremlins"
  chmod +x "${GOQUALITY_TOOLS_DIR}/ratchet" "${GOQUALITY_TOOLS_DIR}/gremlins"

  repo="${BATS_TEST_TMPDIR}/repo"
  module "${repo}" example.com/root
  tested_pkg "${repo}/pkg"
  echo ./pkg > "${repo}/mutation_baseline/packages.txt"
  cd "${repo}"

  lock="${BATS_TEST_TMPDIR}/gates.lock"
  export STUB_STATE="${BATS_TEST_TMPDIR}/stub"
  mkdir -p "${STUB_STATE}"
}

module() { # module DIR PATH: a Go module at DIR with an empty mutation_baseline/
  mkdir -p "$1/mutation_baseline"
  printf 'module %s\n\ngo 1.21\n' "$2" > "$1/go.mod"
}

tested_pkg() { # tested_pkg DIR: a package with a test
  mkdir -p "$1"
  printf 'package p\n\nfunc F() int { return 1 }\n' > "$1/p.go"
  printf 'package p\n\nimport "testing"\n\nfunc TestF(t *testing.T) { _ = F() }\n' > "$1/p_test.go"
}

teardown() {
  # A failed test must not leave its orphan running.
  local pid
  for pid in $(cat "${STUB_STATE}"/*.pid 2> /dev/null); do
    kill -KILL "${pid}" 2> /dev/null || true
  done
}

# gone PID: the process has exited. A zombie has: it holds nothing, and
# its reaper is the subreaper or init it was orphaned to, not this test.
gone() {
  local stat
  stat="$(cat "/proc/$1/stat" 2> /dev/null)" || return 0
  stat="${stat##*) }"
  [[ "${stat:0:1}" == Z ]]
}

assert_no_orphans() {
  local pid n=0
  for pid in $(cat "${STUB_STATE}"/*.pid); do
    n=$((n + 1))
    gone "${pid}" || {
      echo "the stub's test process ${pid} is still running" >&2
      return 1
    }
  done
  ((n > 0))
}

@test "every mutator is set explicitly, so a gremlins upgrade can't change the set" {
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 0 ]]
  for name in arithmetic-base conditionals-boundary conditionals-negation \
    increment-decrement invert-negatives invert-assignments invert-bwassign \
    invert-logical remove-self-assignments; do
    grep -Fx -- "--${name}=true" "${STUB_STATE}/args"
  done
  for name in invert-bitwise invert-loopctrl; do
    grep -Fx -- "--${name}=false" "${STUB_STATE}/args"
  done
}

@test "a test process gremlins leaves behind is killed, and the lock is free, when mutation.sh returns" {
  run flock "${lock}" bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 0 ]]
  assert_no_orphans
  flock -n "${lock}" true
}

@test "nothing mutation.sh starts inherits the caller's lock" {
  run flock "${lock}" bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 0 ]]
  # The stub lists the file descriptors it, and so its test binary, holds.
  [[ -s "${STUB_STATE}/fds" ]]
  run grep -F "${lock}" "${STUB_STATE}/fds"
  [[ "${status}" -eq 1 ]]
}

@test "a test process is killed when gremlins fails" {
  export STUB_EXIT=1
  run flock "${lock}" bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 2 ]]
  assert_no_orphans
  flock -n "${lock}" true
}

@test "a test process is killed when mutation.sh is terminated mid-run" {
  export STUB_READY="${BATS_TEST_TMPDIR}/ready"
  mkfifo "${STUB_READY}"
  flock "${lock}" bash "${GQ}/scripts/mutation.sh" 3>&- &
  run_pid=$!
  # The stub has started its test process and is waiting on it.
  read -r < "${STUB_READY}"
  # mutation.sh is flock's child.
  pkill -TERM -P "${run_pid}"
  # Not `run wait`: its subshell can't wait for this shell's child.
  status=0
  wait "${run_pid}" || status=$?
  [[ "${status}" -eq 143 ]]
  assert_no_orphans
  flock -n "${lock}" true
}

@test "a run killed before its session exists is killed too" {
  export STUB_READY="${BATS_TEST_TMPDIR}/ready"
  mkfifo "${STUB_READY}"
  mkdir "${BATS_TEST_TMPDIR}/path"
  cp "${BATS_TEST_DIRNAME}/testdata/setsid-stalls" "${BATS_TEST_TMPDIR}/path/setsid"
  PATH="${BATS_TEST_TMPDIR}/path:${PATH}" flock "${lock}" bash "${GQ}/scripts/mutation.sh" 3>&- &
  run_pid=$!
  read -r < "${STUB_READY}"
  pkill -TERM -P "${run_pid}"
  status=0
  wait "${run_pid}" || status=$?
  [[ "${status}" -eq 143 ]]
  assert_no_orphans
  flock -n "${lock}" true
}

@test "mutation.sh refuses a package pattern, and a directory that isn't there, before running gremlins" {
  # A directory named ... is still a pattern to go.
  mkdir -p "${repo}/pkg/..."
  for pkg in ./... ./pkg/... ./missing; do
    run bash "${GQ}/scripts/mutation.sh" "--packages=${pkg}"
    [[ "${status}" -eq 2 ]]
    [[ "${output}" == "mutation.sh: root: ${pkg} is not a package directory" ]]
  done
  # Nor from packages.txt.
  echo ./missing > mutation_baseline/packages.txt
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 2 ]]
  [[ ! -e "${STUB_STATE}/args" ]]
}

@test "mutation.sh refuses an argument it doesn't know" {
  run bash "${GQ}/scripts/mutation.sh" --packages ./pkg
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == "usage: "* ]]
  [[ ! -e "${STUB_STATE}/args" ]]
}

@test "mutation.sh fails when gremlins writes no report" {
  export STUB_NO_REPORT=1
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == *"mutation.sh: root: gremlins wrote no report for ./pkg"* ]]
  assert_no_orphans
}

@test "gremlins runs uncached, under the package timeout" {
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 0 ]]
  [[ "$(cat "${STUB_STATE}/goflags")" == -count=1 ]]
  [[ "$(head -2 "${STUB_STATE}/parent")" == $'timeout\n1500' ]]

  export MUTATION_PACKAGE_TIMEOUT=7
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 0 ]]
  [[ "$(head -2 "${STUB_STATE}/parent")" == $'timeout\n7' ]]
}

@test "each mutant has a memory limit: 2G, or goquality.env's MUTATION_TEST_MEMORY" {
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 0 ]]
  [[ "$(grep -Fx -A1 -- --test-memory-limit "${STUB_STATE}/args")" == $'--test-memory-limit\n2G' ]]

  echo 'MUTATION_TEST_MEMORY=5G' > goquality.env
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 0 ]]
  [[ "$(grep -Fx -A1 -- --test-memory-limit "${STUB_STATE}/args")" == $'--test-memory-limit\n5G' ]]
}

@test "a failed gremlins run blames the memory limit only when mutants went over it" {
  export STUB_EXIT=1
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 2 ]]
  [[ "${output}" != *MUTATION_TEST_MEMORY* ]]
}

@test "mutation.sh exits 2 when packages.txt lists nothing, but score.txt has entries" {
  printf '# scores\n./pkg 90.0\n' > mutation_baseline/score.txt
  for list in empty missing; do
    if [[ "${list}" == empty ]]; then
      printf '# nothing\n\n' > mutation_baseline/packages.txt
    else
      rm mutation_baseline/packages.txt
    fi
    run bash "${GQ}/scripts/mutation.sh"
    echo "${output}"
    [[ "${status}" -eq 2 ]]
    [[ "${output}" == "mutation.sh: root: mutation_baseline/score.txt has entries, but mutation_baseline/packages.txt lists no package to mutate" ]]
    [[ ! -e "${STUB_STATE}/args" ]]
  done
}

@test "mutation.sh passes a module that has neither a package list nor scores" {
  rm -r mutation_baseline
  run bash "${GQ}/scripts/mutation.sh"
  echo "${output}"
  [[ "${status}" -eq 0 ]]
  [[ "${output}" == "mutation.sh: root: no packages to mutate yet (mutation_baseline/packages.txt)" ]]
  [[ ! -e "${STUB_STATE}/args" ]]
}

@test "mutation.sh names the tested packages packages.txt leaves out" {
  tested_pkg "${repo}/other"
  tested_pkg "${repo}/deep/er"
  # No tests, so nothing to mutate against.
  mkdir -p "${repo}/untested"
  printf 'package u\n' > "${repo}/untested/u.go"
  run bash "${GQ}/scripts/mutation.sh"
  echo "${output}"
  [[ "${status}" -eq 0 ]]
  [[ "${lines[-1]}" == "mutation.sh: root: packages with tests that mutation_baseline/packages.txt leaves out, so nothing measures them: ./deep/er ./other" ]]

  # All listed, however written: nothing to name.
  printf './pkg/\nother\n./deep/er\n' > mutation_baseline/packages.txt
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 0 ]]
  [[ "${output}" != *"leaves out"* ]]

  # --packages picks a subset on purpose.
  echo ./pkg > mutation_baseline/packages.txt
  run bash "${GQ}/scripts/mutation.sh" --packages=./pkg
  [[ "${status}" -eq 0 ]]
  [[ "${output}" != *"leaves out"* ]]
}

@test "mutation.sh ratchets each GOQUALITY_MODULES module against its own baseline" {
  module "${repo}/nested" example.com/nested
  tested_pkg "${repo}/nested/inner"
  echo ./inner > nested/mutation_baseline/packages.txt
  # One with neither file is skipped.
  module "${repo}/fresh" example.com/fresh
  echo 'GOQUALITY_MODULES="nested fresh"' > goquality.env
  export MUTATION_REPORT_DIR="${BATS_TEST_TMPDIR}/reports"
  run bash "${GQ}/scripts/mutation.sh"
  echo "${output}"
  [[ "${status}" -eq 0 ]]
  [[ "${output}" == *"mutation.sh: fresh: no packages to mutate yet"* ]]
  [[ -f "${MUTATION_REPORT_DIR}/root/1-__pkg.json" ]]
  [[ -f "${MUTATION_REPORT_DIR}/nested/1-__inner.json" ]]
  [[ ! -e "${MUTATION_REPORT_DIR}/fresh" ]]
  mapfile -t calls < "${STUB_STATE}/ratchet"
  [[ "${#calls[@]}" -eq 2 ]]
  [[ "${calls[0]}" == "mutation --module ${repo} --baseline ${repo}/mutation_baseline/score.txt --mode check --new warn --report ./pkg=${MUTATION_REPORT_DIR}/root/1-__pkg.json" ]]
  [[ "${calls[1]}" == "mutation --module ${repo}/nested --baseline ${repo}/nested/mutation_baseline/score.txt --mode check --new warn --report ./inner=${MUTATION_REPORT_DIR}/nested/1-__inner.json" ]]
  # gremlins ran in each module, as it reads the go.mod where it runs.
  [[ "$(cat "${STUB_STATE}/cwds")" == "${repo}"$'\n'"${repo}/nested" ]]
}

@test "mutation.sh --packages sends each package to the innermost module holding it" {
  module "${repo}/nested" example.com/nested
  tested_pkg "${repo}/nested/inner"
  module "${repo}/nested/deeper" example.com/deeper
  tested_pkg "${repo}/nested/deeper/x"
  echo 'GOQUALITY_MODULES="nested nested/deeper"' > goquality.env
  run bash "${GQ}/scripts/mutation.sh" --packages=./nested/inner,./nested/deeper/x,./nested/deeper
  echo "${output}"
  [[ "${status}" -eq 0 ]]
  mapfile -t calls < "${STUB_STATE}/ratchet"
  [[ "${#calls[@]}" -eq 2 ]]
  [[ "${calls[0]}" == "mutation --module ${repo}/nested "*" --report ./inner="* ]]
  [[ "${calls[1]}" == "mutation --module ${repo}/nested/deeper "*" --report ./x="*" --report .="* ]]

  run bash "${GQ}/scripts/mutation.sh" --packages=./nested/missing
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == "mutation.sh: nested: ./missing is not a package directory" ]]
}

@test "mutation.sh checks every module, and exits 1 naming each that regressed" {
  module "${repo}/nested" example.com/nested
  tested_pkg "${repo}/nested/inner"
  echo ./inner > nested/mutation_baseline/packages.txt
  echo 'GOQUALITY_MODULES=nested' > goquality.env
  export RATCHET_REGRESSED="${repo}"
  run bash "${GQ}/scripts/mutation.sh"
  echo "${output}"
  [[ "${status}" -eq 1 ]]
  [[ "$(wc -l < "${STUB_STATE}/ratchet")" -eq 2 ]]
  [[ "${lines[-1]}" == "mutation.sh: mutation scores regressed in: root" ]]
}

@test "mutation.sh checks every module's list before it runs gremlins" {
  module "${repo}/nested" example.com/nested
  echo ./missing > nested/mutation_baseline/packages.txt
  echo 'GOQUALITY_MODULES=nested' > goquality.env
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == "mutation.sh: nested: ./missing is not a package directory" ]]
  [[ ! -e "${STUB_STATE}/args" ]]
}

@test "GOQUALITY_NEW_PACKAGES reaches the ratchet, and a value it doesn't know is refused before any run" {
  echo 'GOQUALITY_NEW_PACKAGES=fail' > goquality.env
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 0 ]]
  [[ "$(cat "${STUB_STATE}/ratchet")" == *" --mode check --new fail "* ]]

  echo 'GOQUALITY_NEW_PACKAGES=yes' > goquality.env
  rm "${STUB_STATE}/args"
  run bash "${GQ}/scripts/mutation.sh"
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == "goquality.env: GOQUALITY_NEW_PACKAGES must be warn or fail, got yes" ]]
  [[ ! -e "${STUB_STATE}/args" ]]
}

@test "a relative MUTATION_REPORT_DIR holds every module's reports" {
  module "${repo}/nested" example.com/nested
  tested_pkg "${repo}/nested/inner"
  echo ./inner > nested/mutation_baseline/packages.txt
  echo 'GOQUALITY_MODULES=nested' > goquality.env
  export MUTATION_REPORT_DIR=reports
  run bash "${GQ}/scripts/mutation.sh"
  echo "${output}"
  [[ "${status}" -eq 0 ]]
  [[ -f "${repo}/reports/root/1-__pkg.json" ]]
  [[ -f "${repo}/reports/nested/1-__inner.json" ]]
}

@test "under GOQUALITY_GOWORK, each module names only its own packages left out" {
  tested_pkg "${repo}/other"
  module "${repo}/nested" example.com/nested
  tested_pkg "${repo}/nested/inner"
  tested_pkg "${repo}/nested/more"
  echo ./inner > nested/mutation_baseline/packages.txt
  printf 'go 1.21\n\nuse (\n\t.\n\t./nested\n)\n' > go.work
  printf 'GOQUALITY_MODULES=nested\nGOQUALITY_GOWORK=go.work\n' > goquality.env
  run bash "${GQ}/scripts/mutation.sh"
  echo "${output}"
  [[ "${status}" -eq 0 ]]
  [[ "${output}" == *"mutation.sh: root: packages with tests that mutation_baseline/packages.txt leaves out, so nothing measures them: ./other"$'\n'* ]]
  [[ "${lines[-1]}" == "mutation.sh: nested: packages with tests that mutation_baseline/packages.txt leaves out, so nothing measures them: ./more" ]]
}
