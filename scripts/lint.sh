#!/usr/bin/env bash
# The linters, over the repo's Go modules and every shell script. Any
# finding fails: there is no baseline to ratchet against. A deliberate
# exception is suppressed at the one place, with the reason, in the tool's
# own syntax (go-quality's README.md).
set -euo pipefail
export LC_ALL=C
# shellcheck source=SCRIPTDIR/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

# ShellCheck is GPL-3.0, so it runs from its image and is never a
# dependency; one pin by digest covers every platform.
SHELLCHECK_IMAGE="koalaman/shellcheck:v0.11.0@sha256:61862eba1fcf09a484ebcc6feea46f1782532571a34ed51fedf90dd25f925a8d"
# Cognitive complexity above this fails; tests are left out, as a table of
# cases reads fine at any score.
GOCOGNIT_OVER=20

failed=()

check() { # check NAME COMMAND...: run one linter, recording a failure
  echo "== ${1}" >&2
  local name="$1"
  shift
  "$@" || failed+=("${name}")
}

lint_go() { # lint_go MODULE_DIR
  local mod="$1" rel files=() dirs=() exported=() nontest=()
  rel="${mod#"${REPO}"}"
  rel="${rel#/}"
  rel="${rel:-.}"
  pushd "${mod}" > /dev/null
  # The module's own files and package directories: gofmt, gosec, gocognit
  # and revive given a directory walk into nested modules too.
  # shellcheck disable=SC2016 # a Go template, not a shell expansion
  mapfile -t files < <(go list -f '{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}
{{end}}{{range .TestGoFiles}}{{$d}}/{{.}}
{{end}}{{range .XTestGoFiles}}{{$d}}/{{.}}
{{end}}{{range .IgnoredGoFiles}}{{$d}}/{{.}}
{{end}}' ./... | sed '/^$/d')
  mapfile -t dirs < <(go list -f '{{.Dir}}' ./...)
  check "${rel}: gofmt" gofmt_clean "$(module_gofmt)" "${files[@]}"
  # Every check, the style ones included: the defaults leave those out, and
  # revive.toml relies on staticcheck for naming and doc comment form. The
  # flag, not a staticcheck.conf, so no repo can drift from the set.
  # ST1000 (a package doc comment) only on exported packages that aren't
  # test helpers.
  check "${rel}: staticcheck" "${TOOLS_BIN}/staticcheck" -checks all,-ST1000 ./...
  mapfile -t exported < <(exported_packages)
  if ((${#exported[@]})); then
    check "${rel}: staticcheck ST1000" "${TOOLS_BIN}/staticcheck" -checks ST1000 "${exported[@]}"
  fi
  check "${rel}: errcheck" "${TOOLS_BIN}/errcheck" -ignoregenerated ./...
  # Not the tests (gosec's default). G104, unhandled errors, is errcheck's.
  check "${rel}: gosec" "${TOOLS_BIN}/gosec" -quiet -exclude-generated -exclude=G104 "${dirs[@]}"
  # Not tests, where a table of cases reads fine at any score. -test=false
  # only skips test files gocognit finds itself, not ones it's handed.
  mapfile -t nontest < <(printf '%s\n' "${files[@]}" | grep -v '_test\.go$' || true)
  if ((${#nontest[@]})); then
    check "${rel}: gocognit" "${TOOLS_BIN}/gocognit" -over "${GOCOGNIT_OVER}" "${nontest[@]}"
  fi
  check "${rel}: revive" "${TOOLS_BIN}/revive" -config "${GQ_DIR}/scripts/revive.toml" -formatter unix -set_exit_status "${files[@]}"
  popd > /dev/null
}

# The packages ST1000 applies to: exported ones, not internal ones,
# commands, or test helpers (a package whose name ends in "test", such as
# dbtest; so a package named latest is skipped too: exempting by name is
# the price of needing no list). GOQUALITY_DOC_EXEMPT is an extended regexp of import paths to
# leave out too.
exported_packages() {
  # The pattern reaches awk through ENVIRON: awk -v would strip its
  # backslashes, so a\.b would match axb.
  go list -f '{{.ImportPath}} {{.Name}}' ./... |
    GOQUALITY_DOC_EXEMPT="${GOQUALITY_DOC_EXEMPT:-}" awk '
      $2 == "main" || $2 ~ /test$/ { next }
      $1 ~ /(^|\/)internal(\/|$)/ { next }
      ENVIRON["GOQUALITY_DOC_EXEMPT"] != "" && $1 ~ ENVIRON["GOQUALITY_DOC_EXEMPT"] { next }
      { print $1 }'
}

# The gofmt of the toolchain that builds the module (its go directive, under
# GOTOOLCHAIN=auto, as tools_build does), not whichever is first on PATH: an
# older gofmt can't parse newer syntax, and formatting changes between
# releases.
module_gofmt() {
  echo "$(GOTOOLCHAIN=auto go env GOROOT)/bin/gofmt"
}

# gofmt -l lists the unformatted files; one it can't parse is reported on
# stderr instead. Either fails.
gofmt_clean() { # gofmt_clean GOFMT FILE...
  local gofmt="$1" out err
  shift
  err="$(mktemp)"
  out="$("${gofmt}" -l "$@" 2> "${err}")" || true
  if [[ -n "${out}" || -s "${err}" ]]; then
    [[ -z "${out}" ]] || printf 'not gofmt-ed:\n%s\n' "${out}" >&2
    cat "${err}" >&2
    rm -f "${err}"
    return 1
  fi
  rm -f "${err}"
}

shell_scripts() {
  git -C "${REPO}" ls-files -z --cached --others --exclude-standard -- '*.sh' '*.bash'
}

lint_shell() {
  local scripts=()
  mapfile -d '' -t scripts < <(shell_scripts)
  ((${#scripts[@]})) || return 0
  check "shfmt" "${TOOLS_BIN}/shfmt" -d -i 2 -ci -sr "${scripts[@]/#/${REPO}/}"
  if ! command -v docker > /dev/null; then
    echo "lint.sh: needs docker, to run shellcheck from its pinned image" >&2
    failed+=("shellcheck (did not run)")
    return
  fi
  docker image inspect "${SHELLCHECK_IMAGE}" > /dev/null 2>&1 || docker pull -q "${SHELLCHECK_IMAGE}" > /dev/null
  check "shellcheck" docker run --rm --network none -v "${REPO}:/mnt:ro" -w /mnt \
    "${SHELLCHECK_IMAGE}" -x "${scripts[@]}"
}

main() {
  tools_build
  for mod in "${GO_MODULES[@]}"; do
    lint_go "${mod}"
  done
  lint_shell

  if ((${#failed[@]})); then
    echo "lint.sh: failed: ${failed[*]}" >&2
    exit 1
  fi
}

# Sourced, it only defines the functions, for its tests.
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main
fi
