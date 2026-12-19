#!/usr/bin/env bash
# Mutation testing with gremlins: it changes the code one way at a time
# (`<` to `<=`, `+` to `-`, ...) and runs the package's tests, which should
# fail. A mutant they don't notice is a survivor: a line the tests run but
# don't check. Scores are ratcheted against mutation_baseline/score.txt: a
# package may not fall more than 2 points below its baseline, and a new one
# needs 80%. It's slow, so CI runs it weekly, not on pull requests.
#
#   ./mutation.sh [--prune|--rebaseline] [--packages=./a,./b]
#
# The packages come from mutation_baseline/packages.txt unless --packages
# names them. Each is a package directory relative to the module root
# (./fsm), not a pattern: gremlins mutates the whole directory tree, but with
# --coverpkg limited to the package, a subpackage's mutants would all be
# "not covered" and silently drop out. With MUTATION_REPORT_DIR set, the
# raw gremlins JSON and the output are kept there.
set -euo pipefail
# shellcheck source=SCRIPTDIR/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

usage() {
  echo "usage: mutation.sh [--prune|--rebaseline] [--packages=./a,./b]" >&2
  exit 2
}

mode=check packages=()
for arg in "$@"; do
  case "${arg}" in
    --prune | --rebaseline) mode="${arg#--}" ;;
    --packages=?*) IFS=, read -r -a packages <<< "${arg#--packages=}" ;;
    *) usage ;;
  esac
done
if ((${#packages[@]} == 0)); then
  mapfile -t packages < <(grep -v -e '^#' -e '^[[:space:]]*$' mutation_baseline/packages.txt || true)
fi
if ((${#packages[@]} == 0)); then
  echo "mutation.sh: no packages to mutate (mutation_baseline/packages.txt)" >&2
  exit 0
fi
for pkg in "${packages[@]}"; do
  [[ -d "${pkg}" && "${pkg}" != *...* ]] || {
    echo "mutation.sh: ${pkg} is not a package directory" >&2
    exit 2
  }
done

# gremlins runs in a session of its own, and whatever is left in it when
# this script exits, however it exits, is killed. gremlins kills a timed-out
# mutant's process group, but a test that starts a group of its own (a
# server it runs in the background, say) leaves that kill, and would run on
# after the run is over.
session='' leader_reaped=''
session_running() {
  local stat
  while read -r stat; do
    # Zombies have exited and hold nothing; their reaper may not be us.
    [[ "${stat}" == Z* ]] || return 0
  done < <(ps -s "${session}" -o stat= || true)
  return 1
}
kill_session() {
  [[ -n "${session}" ]] || return 0
  # Until it is reaped, the leader may not have called setsid yet, and so
  # be in no session of its own. Once reaped, its pid may be another's.
  [[ -n "${leader_reaped}" ]] || kill -KILL "${session}" 2> /dev/null || true
  for _ in {1..100}; do
    session_running || return 0
    pkill -KILL -s "${session}" || true
    sleep 0.1
  done
  echo "mutation.sh: processes in session ${session} survived SIGKILL" >&2
}

# on_signals exit|defer: what HUP, INT and TERM do. Deferred, the last one
# is kept in pending_signal.
pending_signal=
on_signals() {
  local sig code
  for sig in HUP:129 INT:130 TERM:143; do
    code="${sig#*:}"
    # shellcheck disable=SC2064 # the code is fixed when the trap is set
    if [[ "$1" == exit ]]; then
      trap "exit ${code}" "${sig%:*}"
    else
      trap "pending_signal=${code}" "${sig%:*}"
    fi
  done
}

# start_session LOG CMD...: runs CMD in the background as the leader of a new
# session, with stdin from /dev/null and stdout and stderr to LOG, and sets
# session to its pid (= its session id). It inherits no other file
# descriptor: a caller's lock (`flock LOCK ./mutation.sh`) must not outlive
# this script in a process it started.
start_session() {
  local log="$1"
  shift
  # A signal before session is set would leave cleanup nothing to kill.
  on_signals defer
  (
    for fd in /proc/"${BASHPID}"/fd/*; do
      fd="${fd##*/}"
      if ((fd > 2)); then
        exec {fd}>&-
      fi
    done
    # Not a process group leader, as this shell runs without job control, so
    # setsid makes the session without forking: its pid stays ${!}.
    exec setsid "$@"
  ) < /dev/null > "${log}" 2>&1 &
  session=$! leader_reaped=''
  on_signals exit
  [[ -z "${pending_signal}" ]] || exit "${pending_signal}"
}

out="${MUTATION_REPORT_DIR:-}"
cleanup() {
  kill_session
  [[ -n "${MUTATION_REPORT_DIR:-}" ]] || rm -rf "${out}"
}
trap cleanup EXIT
on_signals exit

tools_build
if [[ -z "${out}" ]]; then
  out="$(mktemp -d)"
fi
mkdir -p "${out}"

# Each mutant's tests time out at this many times the package's own test
# time. gremlins' default of 3 times out mutants on a busy machine whose
# tests would pass, and a timeout counts as caught, inflating the score.
timeout_coefficient="${MUTATION_TIMEOUT_COEFFICIENT:-10}"
workers="${MUTATION_WORKERS:-$(($(nproc) < 4 ? $(nproc) : 4))}"

# Every mutator type is set here, so a gremlins bump that changes its
# defaults can't move every repo's scores unannounced: v0.9 turned on the
# four set false below, which stay off until a release enables them on
# purpose.
mutators=(--arithmetic-base=true --conditionals-boundary=true
  --conditionals-negation=true --increment-decrement=true
  --invert-negatives=true --invert-assignments=false --invert-bitwise=false
  --invert-bwassign=false --invert-logical=false --invert-loopctrl=false
  --remove-self-assignments=false)

reports=() n=0
for pkg in "${packages[@]}"; do
  # Numbered, as ./a.b and ./a/b would otherwise share a name.
  n=$((n + 1))
  json="${out}/${n}-$(tr '/.' '__' <<< "${pkg}").json"
  echo "== mutation: ${pkg}" >&2
  # -count=1: a cached run replays in milliseconds, which would make every
  # mutant's timeout so short that survivors time out and count as caught.
  start_session "${json%.json}.log" env GOFLAGS=-count=1 \
    timeout "${MUTATION_PACKAGE_TIMEOUT:-1500}" \
    "${TOOLS_BIN}/gremlins" unleash --workers "${workers}" \
    --timeout-coefficient "${timeout_coefficient}" "${mutators[@]}" \
    --coverpkg "${pkg}" -o "${json}" "${pkg}"
  rc=0
  wait "${session}" || rc=$?
  leader_reaped=1
  kill_session
  session=
  ((rc == 0)) || {
    cat "${json%.json}.log" >&2
    echo "mutation.sh: gremlins failed or timed out on ${pkg}" >&2
    exit 2
  }
  # gremlins v0.6.0 wrote no report for a package it found nothing to mutate
  # in; later ones write an empty one, which ratchet rejects.
  [[ -f "${json}" ]] || {
    echo "mutation.sh: gremlins found nothing to mutate in ${pkg}; take it out of packages.txt" >&2
    exit 2
  }
  reports+=(--report "${pkg}=${json}")
done

"${TOOLS_BIN}/ratchet" mutation --module "${REPO}" --baseline mutation_baseline/score.txt \
  --mode "${mode}" "${reports[@]}"
