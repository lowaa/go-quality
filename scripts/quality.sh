#!/usr/bin/env bash
# Coverage of the repo's Go modules, ratcheted against each module's
# quality_baseline/coverage.txt: a package or the total may not fall more
# than 0.1 points below its baseline, and a new package needs 80%. Each
# package's tests get GOQUALITY_TEST_TIMEOUT, if set, as go test -timeout.
#
#   ./quality.sh                 check: fails on any regression
#   ./quality.sh --prune         after an improvement: tighten the baselines
#   ./quality.sh --rebaseline    rewrite them; deliberate, so its commit says why
set -euo pipefail
# shellcheck source=SCRIPTDIR/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

mode=check
case "${1:-}" in
  "") ;;
  --prune | --rebaseline) mode="${1#--}" ;;
  *)
    echo "usage: quality.sh [--prune|--rebaseline]" >&2
    exit 2
    ;;
esac

tools_build
tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT

failed=()
for mod in "${GO_MODULES[@]}"; do
  name="$(module_name "${mod}")"
  echo "== ${name}: coverage" >&2
  # -coverpkg credits every package with what any package's tests reach, so
  # a package without tests of its own still counts. -count=1, as a cached
  # result replays without coverage of the code it ran.
  #
  # GOQUALITY_COVERAGE_EXCLUDE, an extended regexp of import paths, leaves
  # out packages whose coverage means nothing, such as compile-only stubs.
  all="$(cd "${mod}" && go list ./...)"
  rc=0
  kept="$(grep -v -E "${GOQUALITY_COVERAGE_EXCLUDE:-^$}" <<< "${all}")" || rc=$?
  # grep exits 1 when every package is excluded, and 2 on a bad pattern.
  ((rc < 2)) || {
    echo "quality.sh: GOQUALITY_COVERAGE_EXCLUDE is not a valid extended regexp" >&2
    exit 2
  }
  mapfile -t pkgs < <(sed '/^$/d' <<< "${kept}")
  if ((${#pkgs[@]} == 0)); then
    # A pattern that excludes everything would otherwise switch the ratchet
    # off for a module that has one.
    if grep -qvE '^(#|[[:space:]]*$)' "${mod}/quality_baseline/coverage.txt" 2> /dev/null; then
      echo "quality.sh: ${name}: no packages to measure, but quality_baseline/coverage.txt has entries: check GOQUALITY_COVERAGE_EXCLUDE" >&2
      exit 2
    fi
    echo "quality.sh: ${name}: no packages to measure yet" >&2
    continue
  fi
  printf -v coverpkg '%s,' "${pkgs[@]}"
  coverpkg="${coverpkg%,}"
  (cd "${mod}" && go test -race -count=1 "${GO_TEST_TIMEOUT[@]}" -coverpkg="${coverpkg}" -coverprofile="${tmp}/${name}.out" "${pkgs[@]}" > "${tmp}/${name}.log") || {
    cat "${tmp}/${name}.log" >&2
    echo "quality.sh: ${name}: the tests failed, so coverage means nothing" >&2
    exit 1
  }
  rc=0
  "${TOOLS_BIN}/ratchet" coverage --module "${mod}" --baseline "${mod}/quality_baseline/coverage.txt" \
    --mode "${mode}" --new "${GOQUALITY_NEW_PACKAGES:-warn}" --profile "${tmp}/${name}.out" || rc=$?
  case "${rc}" in
    0) ;;
    1) failed+=("${name}") ;;
    *) exit "${rc}" ;;
  esac
done

if ((${#failed[@]})); then
  echo "quality.sh: coverage regressed in: ${failed[*]}" >&2
  exit 1
fi
