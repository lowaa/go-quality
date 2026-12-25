#!/usr/bin/env bash
# Mutation testing with gremlins: it changes the code one way at a time
# (`<` to `<=`, `+` to `-`, ...) and runs the package's tests, which should
# fail. A mutant they don't notice is a survivor: a line the tests run but
# don't check. Scores are ratcheted against each module's
# mutation_baseline/score.txt: a package may not fall more than 2 points
# below its baseline, and a new one needs 80%. It's slow, so CI runs it
# weekly, not on pull requests.
#
#   ./mutation.sh [--prune|--rebaseline] [--packages=./a,./b]
#
# It covers the root module and each GOQUALITY_MODULES one, each with its
# own mutation_baseline/. A module's packages come from its
# mutation_baseline/packages.txt unless --packages names them. Each is a
# package directory, not a pattern: gremlins mutates the whole directory
# tree, but with --coverpkg limited to the package, a subpackage's mutants
# would all be "not covered" and silently drop out. In packages.txt it is
# relative to that module's root (./fsm); in --packages, to the repo's
# (./nested/fsm), and it goes to the innermost module holding it. With
# MUTATION_REPORT_DIR set, the raw gremlins JSON and the output are kept
# there, in a directory per module.
set -euo pipefail
# shellcheck source=SCRIPTDIR/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

usage() {
  echo "usage: mutation.sh [--prune|--rebaseline] [--packages=./a,./b]" >&2
  exit 2
}

mode=check requested=()
for arg in "$@"; do
  case "${arg}" in
    --prune | --rebaseline) mode="${arg#--}" ;;
    --packages=?*) IFS=, read -r -a requested <<< "${arg#--packages=}" ;;
    *) usage ;;
  esac
done

# pkg_dir DIR: DIR as ./rel, or ".", so that ./a, a and ./a/ compare equal.
pkg_dir() {
  local d="${1%/}"
  d="${d#./}"
  if [[ -z "${d}" || "${d}" == . ]]; then
    echo .
  else
    echo "./${d}"
  fi
}

# has_entries FILE: FILE exists and has a line that isn't a comment or blank.
has_entries() {
  grep -qvE '^(#|[[:space:]]*$)' "$1" 2> /dev/null
}

# The plan: for each module, newline-separated package directories relative
# to it. Every module's packages are checked before anything runs, as a run
# takes hours.
declare -A plan=()
if ((${#requested[@]})); then
  for pkg in "${requested[@]}"; do
    rel="$(pkg_dir "${pkg}")"
    rel="${rel#./}"
    owner="${REPO}" sub="${rel}"
    for mod in "${GO_MODULES[@]:1}"; do
      m="${mod#"${REPO}/"}"
      # The longest match is the innermost module.
      if [[ ("${rel}" == "${m}" || "${rel}" == "${m}/"*) && ${#mod} -gt ${#owner} ]]; then
        owner="${mod}" sub="${rel#"${m}"}" sub="${sub#/}"
      fi
    done
    plan["${owner}"]+="$(pkg_dir "${sub}")"$'\n'
  done
else
  for mod in "${GO_MODULES[@]}"; do
    name="$(module_name "${mod}")"
    list="${mod}/mutation_baseline/packages.txt"
    pkgs="$(grep -vE '^(#|[[:space:]]*$)' "${list}" 2> /dev/null || true)"
    if [[ -z "${pkgs}" ]]; then
      # A lost or emptied list would otherwise switch the ratchet off for a
      # module that has one.
      if has_entries "${mod}/mutation_baseline/score.txt"; then
        echo "mutation.sh: ${name}: mutation_baseline/score.txt has entries, but mutation_baseline/packages.txt lists no package to mutate" >&2
        exit 2
      fi
      echo "mutation.sh: ${name}: no packages to mutate yet (mutation_baseline/packages.txt)" >&2
      continue
    fi
    plan["${mod}"]="${pkgs}"$'\n'
  done
fi
for mod in "${GO_MODULES[@]}"; do
  [[ -n "${plan["${mod}"]:-}" ]] || continue
  while read -r pkg; do
    [[ -d "${mod}/${pkg}" && "${pkg}" != *...* ]] || {
      echo "mutation.sh: $(module_name "${mod}"): ${pkg} is not a package directory" >&2
      exit 2
    }
  done <<< "${plan["${mod}"]%$'\n'}"
done
((${#plan[@]})) || exit 0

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
# gremlins runs in each module's directory, so its -o must not be relative.
out="$(realpath "${out}")"

# Allow for a busy machine. A timeout counts as caught, so a short
# deadline can inflate the score by timing out survivors.
timeout_coefficient="${MUTATION_TIMEOUT_COEFFICIENT:-10}"
workers="${MUTATION_WORKERS:-$(($(nproc) < 4 ? $(nproc) : 4))}"
# For each mutant's whole process group: go test, the compiler, the linker
# and the test binary. A mutant can make a loop that allocates without end,
# and take the machine down within its timeout.
test_memory="${MUTATION_TEST_MEMORY:-2G}"

# Every mutator is named, so a gremlins upgrade that changes its defaults
# can't change every consumer's baseline.
mutators=(--arithmetic-base=true --conditionals-boundary=true
  --conditionals-negation=true --increment-decrement=true
  --invert-negatives=true --invert-assignments=true --invert-bitwise=false
  --invert-bwassign=true --invert-logical=true --invert-loopctrl=false
  --remove-self-assignments=true)

# unlisted MODULE LISTED...: the module's packages with tests that LISTED
# leaves out, so whoever reads the run sees what it never measured.
unlisted() {
  local mod="$1" dir path rel tested
  shift
  local -A listed=()
  for dir in "$@"; do
    listed["$(pkg_dir "${dir}")"]=1
  done
  # Import paths, not directories, which a symlink in the path would make
  # differ from ${mod}. GOWORK=off: in a workspace, go list -m names every
  # module in it, and ./... reaches into the nested ones. -e: without the
  # workspace an import may not resolve, which doesn't change which files
  # are tests. Explicit returns: a command substitution's subshell runs
  # without set -e.
  path="$(cd "${mod}" && GOWORK=off go list -m)" || return 1
  tested="$(cd "${mod}" && GOWORK=off go list -e -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./...)" || return 1
  while read -r dir; do
    [[ -n "${dir}" ]] || continue
    rel="${dir#"${path}"}"
    rel="$(pkg_dir "${rel#/}")"
    [[ -n "${listed["${rel}"]:-}" ]] || echo "${rel}"
  done <<< "${tested}"
}

# mutate_module MODULE: runs gremlins on each of the module's planned
# packages, then ratchets them, leaving the ratchet's exit status in
# ratchet_rc. Not its own: set -e doesn't reach a function whose status is
# tested.
mutate_module() {
  local mod="$1" name dir pkg json n=0 rc listing
  local -a pkgs reports=() left
  name="$(module_name "${mod}")"
  dir="${out}/${name}"
  mkdir -p "${dir}"
  mapfile -t pkgs <<< "${plan["${mod}"]%$'\n'}"
  for pkg in "${pkgs[@]}"; do
    # Numbered, as ./a.b and ./a/b would otherwise share a name.
    n=$((n + 1))
    json="${dir}/${n}-$(tr '/.' '__' <<< "${pkg}").json"
    echo "== ${name}: mutation: ${pkg}" >&2
    # -count=1: a cached run replays in milliseconds, which would make every
    # mutant's timeout so short that survivors time out and count as caught.
    start_session "${json%.json}.log" env -C "${mod}" GOFLAGS=-count=1 \
      timeout "${MUTATION_PACKAGE_TIMEOUT:-1500}" \
      "${TOOLS_BIN}/gremlins" unleash --workers "${workers}" \
      --timeout-coefficient "${timeout_coefficient}" \
      --test-memory-limit "${test_memory}" "${mutators[@]}" \
      --coverpkg "${pkg}" -o "${json}" "${pkg}"
    rc=0
    wait "${session}" || rc=$?
    leader_reaped=1
    kill_session
    session=
    ((rc == 0)) || {
      cat "${json%.json}.log" >&2
      echo "mutation.sh: ${name}: gremlins failed or timed out on ${pkg}" >&2
      # With every mutant over the limit, gremlins reports only that none
      # reached a verdict.
      if grep -qE '"reason": *"memory_limit"' "${json}" 2> /dev/null; then
        echo "mutation.sh: ${name}: mutants of ${pkg} went over the memory limit, ${test_memory}: if its build or tests need more than that, raise MUTATION_TEST_MEMORY" >&2
      fi
      exit 2
    }
    [[ -f "${json}" ]] || {
      echo "mutation.sh: ${name}: gremlins wrote no report for ${pkg}" >&2
      exit 2
    }
    reports+=(--report "${pkg}=${json}")
  done

  ratchet_rc=0
  "${TOOLS_BIN}/ratchet" mutation --module "${mod}" --baseline "${mod}/mutation_baseline/score.txt" \
    --mode "${mode}" --new "${GOQUALITY_NEW_PACKAGES:-warn}" "${reports[@]}" || ratchet_rc=$?
  # Only for the module's own list: --packages picks a subset on purpose.
  if ((${#requested[@]} == 0)); then
    listing="$(unlisted "${mod}" "${pkgs[@]}")" || {
      echo "mutation.sh: ${name}: go list failed, so the packages left out are unknown" >&2
      exit 2
    }
    mapfile -t left < <(sed '/^$/d' <<< "${listing}")
    if ((${#left[@]})); then
      echo "mutation.sh: ${name}: packages with tests that mutation_baseline/packages.txt leaves out, so nothing measures them: ${left[*]}" >&2
    fi
  fi
}

failed=()
for mod in "${GO_MODULES[@]}"; do
  [[ -n "${plan["${mod}"]:-}" ]] || continue
  mutate_module "${mod}"
  case "${ratchet_rc}" in
    0) ;;
    1) failed+=("$(module_name "${mod}")") ;;
    *) exit "${ratchet_rc}" ;;
  esac
done

if ((${#failed[@]})); then
  echo "mutation.sh: mutation scores regressed in: ${failed[*]}" >&2
  exit 1
fi
