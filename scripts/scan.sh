#!/usr/bin/env bash
# Security scans: govulncheck over the repo's Go modules, and gitleaks over the
# repo. Report-only, unless GOQUALITY_SCAN_FAIL_ON_FINDINGS is 1: findings
# don't fail a scan, only a scanner that breaks does. SARIF goes to
# ${SCAN_REPORT_DIR:-security-reports}; CI uploads it to GitHub code scanning.
# With SCAN_BASE_REF set (CI sets it to a pull request's base, or a push's
# previous head), gitleaks covers the commits <base>..HEAD; otherwise the
# working tree.
set -euo pipefail
# shellcheck source=SCRIPTDIR/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

SCAN_REPORT_DIR="${SCAN_REPORT_DIR:-${REPO}/security-reports}"

# govulncheck's SARIF lists every vulnerability it knows of in the
# dependencies; a finding in the standard library means a Go toolchain bump.
# Its memory is bounded, as it can take several GiB on a large module.
# govulncheck can write the same call stack twice in a result, which code
# scanning's upload rejects outright, so the report goes through
# `sarif dedupe` (cmd/sarif) here, and a local run writes what CI uploads.
# A run that breaks leaves no report behind, rather than an empty one that
# reads as clean.
scan_go() { # scan_go MODULE_DIR NAME
  local out="${SCAN_REPORT_DIR}/govulncheck-$2.sarif"
  (cd "$1" && GOMEMLIMIT=3GiB GOMAXPROCS=2 with_module_go \
    "${TOOLS_BIN}/govulncheck" -format sarif ./...) |
    "${TOOLS_BIN}/sarif" dedupe > "${out}.tmp" || {
    rm -f "${out}.tmp"
    echo "scan.sh: govulncheck or its report's clean-up failed in $2" >&2
    return 1
  }
  mv "${out}.tmp" "${out}"
}

# --redact: a match is never printed or written to the SARIF. gitleaks
# exits 0 when its git log fails (an unknown base, a shallow clone), with a
# report that reads as clean, so the base is checked first. A run that breaks
# part way still writes what it had found; that partial report is removed.
scan_secrets() {
  local out="${SCAN_REPORT_DIR}/gitleaks.sarif" scan
  local args=(--redact --no-banner --log-level error --exit-code 0
    --report-format sarif --report-path "${out}")
  if [[ -n "${base}" ]]; then
    git rev-parse --verify --quiet "${base}^{commit}" > /dev/null || {
      echo "scan.sh: SCAN_BASE_REF ${base} is not a commit here" >&2
      return 1
    }
    scan=(git "${args[@]}" --log-opts "${base}..HEAD" .)
  else
    scan=(dir "${args[@]}" .)
  fi
  "${TOOLS_BIN}/gitleaks" "${scan[@]}" || {
    rm -f "${out}"
    echo "scan.sh: gitleaks failed" >&2
    return 1
  }
}

# Whether findings fail the scan. A value it doesn't know is refused, rather
# than leave a gate off that the repo meant to turn on.
fail_on_findings() {
  case "${GOQUALITY_SCAN_FAIL_ON_FINDINGS:-0}" in
    0) echo false ;;
    1) echo true ;;
    *)
      echo "scan.sh: GOQUALITY_SCAN_FAIL_ON_FINDINGS is ${GOQUALITY_SCAN_FAIL_ON_FINDINGS}, not 0 or 1" >&2
      return 2
      ;;
  esac
}

main() {
  local gate
  gate="$(fail_on_findings)" || return
  mkdir -p "${SCAN_REPORT_DIR}"
  # An earlier run's report would be checked as if it were this one's.
  [[ "${gate}" == false ]] || rm -f "${SCAN_REPORT_DIR}"/*.sarif
  tools_build
  # A push that creates a branch has an all-zero "before": there's no base.
  base="${SCAN_BASE_REF:-}"
  [[ ! "${base}" =~ ^0+$ ]] || base=""

  for mod in "${GO_MODULES[@]}"; do
    scan_go "${mod}" "$(module_name "${mod}")"
  done
  scan_secrets
  echo "scan.sh: reports in ${SCAN_REPORT_DIR}" >&2
  [[ "${gate}" == false ]] || "${TOOLS_BIN}/sarif" check "${SCAN_REPORT_DIR}"
}

# Sourced, it only defines the functions, for its tests.
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main
fi
