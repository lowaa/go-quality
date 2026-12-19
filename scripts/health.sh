#!/usr/bin/env bash
# The repo health report: dead code, duplication, complexity, test strength
# and churn, for a periodic audit to read. Report-only: a finding never
# fails it, only a collector that breaks does, and the report is written
# either way, saying which sections are partial. Mutation testing isn't
# rerun: test strength comes from the committed baselines.
#
#   ./health.sh [--out DIR] [--window-days N]
#
# health.json (schema in go-quality's README.md) and health.md go to DIR,
# default health-report/. The churn window is N days, default
# GOQUALITY_HEALTH_WINDOW_DAYS or 90.
set -euo pipefail
export LC_ALL=C
# shellcheck source=SCRIPTDIR/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

usage() {
  echo "usage: health.sh [--out DIR] [--window-days N]" >&2
  exit 2
}

# dupl's minimum clone size, in syntax nodes: about 15 lines of Go. At 50 it
# reports six-line sort comparators; golangci-lint's 150 misses most
# copied functions.
DUPL_THRESHOLD="${GOQUALITY_HEALTH_DUPL_THRESHOLD:-75}"

# broke WHAT: records a collector that broke. Its section is then partial,
# and health exits 1 once the report is written.
broke() {
  echo "health.sh: ${1}" >&2
  echo "${1}" >> "${raw}/errors"
}

# collect NAME OUT COMMAND...: runs a collector into OUT, and leaves no OUT
# behind when it breaks, rather than one that reads as clean.
collect() {
  local name="$1" out="$2"
  shift 2
  "$@" > "${out}" 2> "${out}.err" || {
    rm -f "${out}"
    broke "${name} failed: $(head -c 2000 "${out}.err" | tr '\n' ' ')"
  }
  rm -f "${out}.err"
}

# staticcheck exits 1 when it reports anything: only a higher status, or a
# finding that isn't U1000 (a compile error), means it broke.
staticcheck_unused() {
  local rc=0
  "${TOOLS_BIN}/staticcheck" -checks U1000 -f json ./... || rc=$?
  ((rc <= 1))
}

# The module's own non-test Go files, relative to it, without generated
# ones: dupl and gocognit given a directory would walk into nested modules
# and vendor/.
source_files() {
  local files
  # shellcheck disable=SC2016 # a Go template, not a shell expansion
  files="$(go list -f '{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}
{{end}}{{range .CgoFiles}}{{$d}}/{{.}}
{{end}}' ./...)" || return 1
  sed '/^$/d' <<< "${files}" | while IFS= read -r f; do
    grep -qE '^// Code generated .* DO NOT EDIT\.$' "${f}" || realpath --relative-to=. "${f}"
  done
}

complexity() { # complexity FILES_LIST
  if [[ ! -s "$1" ]]; then
    echo '[]'
    return
  fi
  local files
  mapfile -t files < "$1"
  "${TOOLS_BIN}/gocognit" -json "${files[@]}"
}

collect_module() { # collect_module MODULE_DIR N
  local mod="$1" dir="${raw}/modules/$2" rel name
  rel="${mod#"${REPO}"}"
  rel="${rel#/}"
  rel="${rel:-.}"
  name="$(module_name "${mod}")"
  mkdir -p "${dir}"
  echo "${rel}" > "${dir}/dir"
  echo "== ${name}: dead code, duplication, complexity" >&2
  pushd "${mod}" > /dev/null
  collect "${name}: deadcode" "${dir}/deadcode.json" with_module_go "${TOOLS_BIN}/deadcode" -test -json ./...
  collect "${name}: staticcheck" "${dir}/staticcheck.json" staticcheck_unused
  if source_files > "${dir}/files" 2> "${dir}/files.err"; then
    collect "${name}: dupl" "${dir}/dupl.txt" "${TOOLS_BIN}/dupl" -files -t "${DUPL_THRESHOLD}" < "${dir}/files"
    collect "${name}: gocognit" "${dir}/gocognit.json" complexity "${dir}/files"
  else
    broke "${name}: go list failed, so no duplication or complexity: $(head -c 2000 "${dir}/files.err" | tr '\n' ' ')"
  fi
  popd > /dev/null
  baseline_updated "${mod}/quality_baseline/coverage.txt" "${dir}/coverage.updated"
  baseline_updated "${mod}/mutation_baseline/score.txt" "${dir}/mutation.updated"
}

# When a baseline was last committed, or "uncommitted" when the working
# tree's copy isn't what was.
baseline_updated() { # baseline_updated FILE OUT
  [[ -f "$1" ]] || return 0
  local when=""
  if [[ -z "$(git -C "${REPO}" status --porcelain -- "$1" 2> /dev/null)" ]]; then
    when="$(git -C "${REPO}" log -1 --format=%cI -- "$1" 2> /dev/null || true)"
  fi
  echo "${when:-uncommitted}" > "$2"
}

# The window's history: each file's commits, lines and authors. Merges are
# left out, as their changes are their parents'; renames are a delete and
# an add, so a moved file starts afresh.
collect_history() {
  echo "== churn: the last ${window_days} days" >&2
  git -C "${REPO}" rev-parse HEAD > "${raw}/head" 2> /dev/null || rm -f "${raw}/head"
  collect "git log" "${raw}/git.log" git -C "${REPO}" log --no-merges --no-renames --numstat \
    --format='@@@%H%x09%aE' --since="${window_days} days ago"
}

# A repo's own collectors (GOQUALITY_HEALTH_COMMANDS: scripts relative to
# the root, space separated), each printing the contract's JSON on stdout.
collect_extra() {
  local n=0 cmd
  mkdir -p "${raw}/extra"
  for cmd in ${GOQUALITY_HEALTH_COMMANDS:-}; do
    n=$((n + 1))
    echo "== ${cmd}" >&2
    echo "${cmd}" > "${raw}/extra/${n}.name"
    if [[ ! -f "${REPO}/${cmd}" ]]; then
      broke "${cmd}: GOQUALITY_HEALTH_COMMANDS names it, but there is no such file"
      continue
    fi
    collect "${cmd}" "${raw}/extra/${n}.json" bash "${REPO}/${cmd}"
  done
}

main() {
  default_out="${REPO}/health-report"
  out="${default_out}" window_days="${GOQUALITY_HEALTH_WINDOW_DAYS:-90}"
  while (($#)); do
    case "$1" in
      --out)
        (($# > 1)) || usage
        out="$2"
        shift
        ;;
      --out=?*) out="${1#--out=}" ;;
      --window-days)
        (($# > 1)) || usage
        window_days="$2"
        shift
        ;;
      --window-days=?*) window_days="${1#--window-days=}" ;;
      *) usage ;;
    esac
    shift
  done
  [[ "${window_days}" =~ ^[1-9][0-9]*$ ]] || {
    echo "health.sh: the window must be a whole number of days, not ${window_days}" >&2
    exit 2
  }

  tools_build
  raw="$(mktemp -d)"
  trap 'rm -rf "${raw}"' EXIT

  collect_history
  local n=0 mod
  for mod in "${GO_MODULES[@]}"; do
    n=$((n + 1))
    collect_module "${mod}" "${n}"
  done
  (cd "${REPO}" && collect_extra)

  # The default directory ignores itself: adopt.sh leaves a repo's
  # .gitignore as the repo has it, so a repo adopted before health.sh
  # existed has no entry for it.
  if [[ "${out}" == "${default_out}" ]]; then
    mkdir -p "${out}"
    echo '*' > "${out}/.gitignore"
  fi
  "${TOOLS_BIN}/health" --repo "${REPO}" --raw "${raw}" --out "${out}" --window-days "${window_days}"
}

# Sourced, it only defines the functions, for its tests.
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
