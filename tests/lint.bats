#!/usr/bin/env bats
# scripts/lint.sh, on a scratch module. Its helpers, sourced: which gofmt it
# runs, what gofmt_clean fails on, and which packages ST1000 applies to.
# And the whole script, with the real tools: a clean repo passes, and one
# planted finding per tool fails the run and names that tool, so a linter
# that stops running, or stops failing, fails here. shellcheck needs docker,
# as lint.sh does.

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

# clean_repo: a git repo lint.sh passes, with a shell script so that shfmt
# and shellcheck run too. Its files are added, as a developer's global git
# ignore could otherwise hide them from lint.sh.
clean_repo() {
  printf '// Package widget is a scratch module for lint.sh.\npackage widget\n' > "${mod}/widget.go"
  printf '#!/usr/bin/env bash\necho "$1"\n' > "${mod}/run.sh"
  git -C "${mod}" init -q
  git -C "${mod}" add -f .
}

# plant FILE CONTENT: one finding, in an otherwise clean repo.
plant() {
  clean_repo
  printf '%s\n' "$2" > "${mod}/$1"
  git -C "${mod}" add -f "$1"
}

# lint_fails_with TOOL: lint.sh failed, on that tool alone.
lint_fails_with() {
  run bash "${GQ}/scripts/lint.sh"
  echo "${output}"
  [[ "${status}" -eq 1 ]]
  [[ "${lines[-1]}" == "lint.sh: failed: $1" ]]
}

@test "lint.sh passes a clean repo, running every linter" {
  clean_repo
  run bash "${GQ}/scripts/lint.sh"
  echo "${output}"
  [[ "${status}" -eq 0 ]]
  for tool in gofmt staticcheck "staticcheck ST1000" errcheck gosec gocognit revive; do
    [[ "${output}" == *"== .: ${tool}"$'\n'* ]]
  done
  [[ "${output}" == *"== shfmt"$'\n'* && "${output}" == *"== shellcheck"* ]]
}

@test "lint.sh fails on a gofmt finding" {
  plant bad.go $'package widget\n\nfunc  F() {}'
  lint_fails_with ".: gofmt"
}

@test "lint.sh fails on a staticcheck finding" {
  plant bad.go $'package widget\n\n// F compares s with itself.\nfunc F(s string) bool { return s == s }'
  lint_fails_with ".: staticcheck"
  [[ "${output}" == *"bad.go:4:"*"SA4000"* ]]
}

@test "lint.sh fails on an exported package without a doc comment" {
  plant widget.go 'package widget'
  lint_fails_with ".: staticcheck ST1000"
}

@test "lint.sh fails on an errcheck finding" {
  plant bad.go $'package widget\n\nimport "os"\n\n// F drops the error.\nfunc F() { os.Remove("x") }'
  lint_fails_with ".: errcheck"
  [[ "${output}" == *"bad.go:6:"* ]]
}

@test "lint.sh fails on a gosec finding" {
  plant bad.go $'package widget\n\nimport "crypto/md5"\n\n// F hashes b.\nfunc F(b []byte) [16]byte { return md5.Sum(b) }'
  lint_fails_with ".: gosec"
  [[ "${output}" == *"G401"* ]]
}

@test "lint.sh fails on a gocognit finding" {
  # A loop of five ifs, each with an if inside: a cognitive complexity of
  # 26 (one per branch, plus one per level it is nested), nested no deeper
  # than revive allows.
  plant bad.go 'package widget

// F nests.
func F(a, b, c int) int {
	n := 0
	for i := 0; i < a; i++ {
		if b > 0 {
			if c > 0 {
				n++
			}
		}
		if b > 0 {
			if c > 0 {
				n++
			}
		}
		if b > 0 {
			if c > 0 {
				n++
			}
		}
		if b > 0 {
			if c > 0 {
				n++
			}
		}
		if b > 0 {
			if c > 0 {
				n++
			}
		}
	}
	return n
}'
  lint_fails_with ".: gocognit"
}

@test "lint.sh fails on a revive finding" {
  plant bad.go $'package widget\n\n// F takes too many.\nfunc F(a, b, c, d, e, f, g int) int { return a + b + c + d + e + f + g }'
  lint_fails_with ".: revive"
  [[ "${output}" == *"argument-limit"* ]]
}

@test "lint.sh fails on a shfmt finding" {
  plant run.sh $'#!/usr/bin/env bash\nif true; then\n    echo "$1"\nfi'
  lint_fails_with "shfmt"
}

@test "lint.sh fails on a shellcheck finding" {
  plant run.sh $'#!/usr/bin/env bash\necho $1'
  lint_fails_with "shellcheck"
  [[ "${output}" == *"SC2086"* ]]
}

@test "lint.sh runs every linter after one fails, and names each that failed" {
  plant bad.go $'package widget\n\nimport "os"\n\n// F drops the error.\nfunc F() { os.Remove("x") }'
  printf '#!/usr/bin/env bash\necho $1\n' > "${mod}/run.sh"
  lint_fails_with ".: errcheck shellcheck"
}
