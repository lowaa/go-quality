#!/usr/bin/env bats
# scripts/lint.sh's helpers, sourced from a scratch module: which gofmt it
# runs, what gofmt_clean fails on, and which packages ST1000 applies to.

setup() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  mod="${BATS_TEST_TMPDIR}/widget"
  mkdir -p "${mod}"
  printf 'module example.com/widget\n\ngo 1.21\n' > "${mod}/go.mod"
  cd "${mod}"
  # shellcheck source=../scripts/lint.sh
  . "${GQ}/scripts/lint.sh"
}

package() { # package DIR NAME
  mkdir -p "${mod}/$1"
  printf 'package %s\n' "$2" > "${mod}/$1/$2.go"
}

@test "lint uses the module toolchain's gofmt, not the first on PATH" {
  # A gofmt on PATH that finds fault with everything.
  mkdir -p "${BATS_TEST_TMPDIR}/bin"
  printf '#!/usr/bin/env bash\necho "%s"\n' "everything.go" > "${BATS_TEST_TMPDIR}/bin/gofmt"
  chmod +x "${BATS_TEST_TMPDIR}/bin/gofmt"
  PATH="${BATS_TEST_TMPDIR}/bin:${PATH}"
  package . widget

  [[ "$(module_gofmt)" == "$(GOTOOLCHAIN=auto go env GOROOT)/bin/gofmt" ]]
  run gofmt_clean "$(module_gofmt)" "${mod}/widget.go"
  [[ "${status}" -eq 0 ]]
}

@test "gofmt_clean fails on an unformatted file and names it" {
  printf 'package widget\nfunc  F() {}\n' > "${mod}/widget.go"
  run gofmt_clean "$(module_gofmt)" "${mod}/widget.go"
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *"not gofmt-ed:"*"widget.go"* ]]
}

@test "gofmt_clean fails on a file gofmt can't parse" {
  printf 'package widget\nfunc F( {\n' > "${mod}/widget.go"
  run gofmt_clean "$(module_gofmt)" "${mod}/widget.go"
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *"widget.go"* ]]
}

@test "ST1000 applies to exported packages, not internal ones, commands, test helpers or exemptions" {
  package . widget
  package sub sub
  package internal/secret secret
  package cmd/tool main
  package widgettest widgettest
  package legacy legacy
  GOQUALITY_DOC_EXEMPT='/legacy$'

  run exported_packages
  [[ "${status}" -eq 0 ]]
  [[ "${output}" == $'example.com/widget\nexample.com/widget/sub' ]]
}

@test "GOQUALITY_DOC_EXEMPT is a regexp, its backslashes kept" {
  package a.b ab
  package axb axb
  GOQUALITY_DOC_EXEMPT='/a\.b$'

  run exported_packages
  [[ "${output}" == "example.com/widget/axb" ]]
}
