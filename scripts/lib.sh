#!/usr/bin/env bash
# Sourced by the scripts beside it. A repo runs them from its root, through
# its own thin test.sh/quality.sh/... (README.md): REPO is that root, and
# GQ_DIR is this go-quality checkout, usually read-only in the module cache.
# It builds the pinned tools (go.mod's tool directives) and go-quality's own
# commands (ratchet, sarif, health) into a cache directory, and sets TOOLS_BIN to it.
# shellcheck disable=SC2034 # TOOLS_BIN, GO_MODULES, GO_TEST_TIMEOUT and GQ_DIR are for the scripts that source it

GQ_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REPO="$(pwd)"

# A repo's settings, if it has any: GOQUALITY_MODULES,
# GOQUALITY_COVERAGE_EXCLUDE, GOQUALITY_DOC_EXEMPT, ... (README.md).
if [[ -f "${REPO}/goquality.env" ]]; then
  # shellcheck source=/dev/null # the calling repo's file
  . "${REPO}/goquality.env"
fi

# Each module is checked against its own go.mod, as its users build it.
# GOQUALITY_GOWORK names a go.work to use instead, for local work across
# repos; CI never sets it.
if [[ -n "${GOQUALITY_GOWORK:-}" ]]; then
  # go needs an absolute path here.
  GOWORK="$(realpath "${GOQUALITY_GOWORK}")"
  export GOWORK
else
  export GOWORK=off
fi

# The cache key covers everything a build reads, the toolchain included, so
# a version bump or a change to the ratchet CLI rebuilds, and nothing else
# does.
tools_key() {
  {
    (cd "${GQ_DIR}" && GOWORK=off GOTOOLCHAIN=auto go env GOVERSION)
    cat "${GQ_DIR}/go.mod" "${GQ_DIR}/go.sum"
    find "${GQ_DIR}/cmd" "${GQ_DIR}/internal" -name '*.go' -not -name '*_test.go' -print0 2> /dev/null |
      sort -z | xargs -0 -r cat
  } | sha256sum | cut -c1-16
}

# The root of the toolchain that builds the module in the current directory:
# its go directive's, under GOTOOLCHAIN=auto, as tools_build uses.
module_goroot() {
  GOTOOLCHAIN=auto go env GOROOT
}

# x/tools asks go for the standard library's language version with
# GO111MODULE=off. An older Go on PATH cannot switch toolchains in that
# mode and reports its own version instead (golang/go#68495).
with_module_go() {
  local root
  root="$(module_goroot)" || return 1
  PATH="${root}/bin:${PATH}" "$@"
}

# The tools type-check with the go/types they were built with, so they must
# be built by the module's own toolchain, or they reject newer language
# features: GOTOOLCHAIN=auto fetches it where the installed Go is older.
tools_build() {
  local dir tmp
  dir="${GOQUALITY_TOOLS_DIR:-${XDG_CACHE_HOME:-${HOME}/.cache}/go-quality/tools-$(tools_key)}"
  if [[ ! -f "${dir}/.built" ]]; then
    echo "tools: building the pinned tools into ${dir}" >&2
    mkdir -p "$(dirname "${dir}")"
    tmp="$(mktemp -d "${dir}.XXXXXX")"
    (
      cd "${GQ_DIR}"
      GOWORK=off GOTOOLCHAIN=auto go build -o "${tmp}/" tool ./cmd/ratchet ./cmd/sarif ./cmd/health
    ) || {
      rm -rf "${tmp}"
      return 1
    }
    touch "${tmp}/.built"
    # A concurrent run may have won the race; its directory is as good.
    mv -T "${tmp}" "${dir}" 2> /dev/null || rm -rf "${tmp}"
  fi
  TOOLS_BIN="${dir}"
}

# The Go modules the scripts check: the repo's root module, and any nested
# ones it names in GOQUALITY_MODULES (space separated, relative to the root).
# tools/ holds only the go-quality pin, so it is never one of them.
GO_MODULES=("${REPO}")
for _mod in ${GOQUALITY_MODULES:-}; do
  # A mistyped name would otherwise drop the module from every check.
  [[ -f "${REPO}/${_mod}/go.mod" ]] || {
    echo "goquality.env: GOQUALITY_MODULES names ${_mod}, which has no go.mod" >&2
    exit 2
  }
  GO_MODULES+=("${REPO}/${_mod}")
done
unset _mod

# What the ratchets do with a package that has no baseline entry yet:
# checked here, as a mistyped value found only after a mutation run's hours
# would waste them.
case "${GOQUALITY_NEW_PACKAGES:-warn}" in
  warn | fail) ;;
  *)
    echo "goquality.env: GOQUALITY_NEW_PACKAGES must be warn or fail, got ${GOQUALITY_NEW_PACKAGES}" >&2
    exit 2
    ;;
esac

# The -timeout flag for go test, from GOQUALITY_TEST_TIMEOUT, as an array
# that is empty when it is unset.
GO_TEST_TIMEOUT=()
if [[ -n "${GOQUALITY_TEST_TIMEOUT:-}" ]]; then
  GO_TEST_TIMEOUT=("-timeout=${GOQUALITY_TEST_TIMEOUT}")
fi

# A module's name in reports and file names: "root" for the repo's own, else
# its path with / as _.
module_name() { # module_name MODULE_DIR
  local rel="${1#"${REPO}"}"
  rel="${rel#/}"
  rel="${rel:-root}"
  echo "${rel//\//_}"
}
