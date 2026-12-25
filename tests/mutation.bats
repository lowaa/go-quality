#!/usr/bin/env bats
# scripts/mutation.sh: which packages it accepts, how it runs gremlins, and
# its hold on what it starts, with a stub gremlins that leaves a fake test
# binary behind, as gremlins v0.6.0 did when a mutant's tests timed out, and
# as a test that leaves gremlins' process group still can: the test binary,
# which ignores SIGTERM here, is orphaned. The run is under a caller's
# flock, as on a shared machine.

setup() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  export GOQUALITY_TOOLS_DIR="${BATS_TEST_TMPDIR}/tools"
  mkdir -p "${GOQUALITY_TOOLS_DIR}"
  touch "${GOQUALITY_TOOLS_DIR}/.built"
  printf '#!/usr/bin/env bash\n' > "${GOQUALITY_TOOLS_DIR}/ratchet"
  cp "${BATS_TEST_DIRNAME}/testdata/gremlins-orphans" "${GOQUALITY_TOOLS_DIR}/gremlins"
  chmod +x "${GOQUALITY_TOOLS_DIR}/ratchet" "${GOQUALITY_TOOLS_DIR}/gremlins"

  repo="${BATS_TEST_TMPDIR}/repo"
  mkdir -p "${repo}/pkg" "${repo}/mutation_baseline"
  echo ./pkg > "${repo}/mutation_baseline/packages.txt"
  cd "${repo}"

  lock="${BATS_TEST_TMPDIR}/gates.lock"
  export STUB_STATE="${BATS_TEST_TMPDIR}/stub"
  mkdir -p "${STUB_STATE}"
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
    [[ "${output}" == "mutation.sh: ${pkg} is not a package directory" ]]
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
  [[ "${output}" == *"mutation.sh: gremlins wrote no report for ./pkg"* ]]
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
