#!/usr/bin/env bats
# scripts/adopt.sh, offline: the release tags come from a local repository
# (GOQUALITY_REMOTE), and `go mod tidy` is stubbed, since it would fetch the
# pinned go-quality.

setup() {
  GQ="$(cd "${BATS_TEST_DIRNAME}/.." && pwd)"
  remote="${BATS_TEST_TMPDIR}/remote"
  git init -q "${remote}"
  git -C "${remote}" -c user.email=t@example.com -c user.name=t commit -q --allow-empty -m one
  git -C "${remote}" -c user.email=t@example.com -c user.name=t tag -a v0.9.0 -m v0.9.0
  git -C "${remote}" -c user.email=t@example.com -c user.name=t commit -q --allow-empty -m two
  git -C "${remote}" -c user.email=t@example.com -c user.name=t tag -a v0.9.1 -m v0.9.1
  sha_old="$(git -C "${remote}" rev-parse 'v0.9.0^{commit}')"
  sha_new="$(git -C "${remote}" rev-parse 'v0.9.1^{commit}')"
  export GOQUALITY_REMOTE="${remote}"

  # go itself, except `go mod tidy`, which is recorded instead.
  stubs="${BATS_TEST_TMPDIR}/bin"
  mkdir -p "${stubs}"
  real_go="$(command -v go)"
  cat > "${stubs}/go" << EOF
#!/usr/bin/env bash
if [[ "\$1 \$2" == "mod tidy" ]]; then
  echo "tidy in \$(pwd)" >> "${BATS_TEST_TMPDIR}/tidy.log"
  exit 0
fi
exec "${real_go}" "\$@"
EOF
  chmod +x "${stubs}/go"
  PATH="${stubs}:${PATH}"

  repo="${BATS_TEST_TMPDIR}/widget"
  mkdir -p "${repo}"
  printf 'module example.com/widget\n\ngo 1.21\n' > "${repo}/go.mod"
}

adopt() { # adopt VERSION
  run bash "${GQ}/scripts/adopt.sh" "${repo}" "$1"
}

@test "a first adoption writes the template, pinned to the release's commit" {
  adopt v0.9.0
  [[ "${status}" -eq 0 ]]
  grep -qF "reusable-go.yml@${sha_old} # v0.9.0" "${repo}/.github/workflows/ci.yml"
  grep -qF "reusable-mutation.yml@${sha_old} # v0.9.0" "${repo}/.github/workflows/mutation.yml"
  grep -qF 'require github.com/lowaa/go-quality v0.9.0' "${repo}/tools/go.mod"
  grep -qF 'module example.com/widget/tools' "${repo}/tools/go.mod"
  [[ -x "${repo}/test.sh" && -x "${repo}/tools/goquality.sh" ]]
  grep -qF "tidy in ${repo}/tools" "${BATS_TEST_TMPDIR}/tidy.log"
}

@test "an adoption ends by naming the commands that start both baselines" {
  adopt v0.9.0
  [[ "${status}" -eq 0 ]]
  [[ "${lines[-1]}" == *"./quality.sh --rebaseline"* ]]
  [[ "${lines[-1]}" == *"./mutation.sh --rebaseline"* ]]
}

@test "a later adoption moves a workflow's pin and keeps what the repo set in it" {
  adopt v0.9.0
  # A repo whose tests start containers needs a longer mutation job.
  sed -i 's/^    with:$/    with:\n      timeout-minutes: 240/' "${repo}/.github/workflows/mutation.yml"
  grep -qF 'timeout-minutes: 240' "${repo}/.github/workflows/mutation.yml"

  adopt v0.9.1
  [[ "${status}" -eq 0 ]]
  grep -qF 'timeout-minutes: 240' "${repo}/.github/workflows/mutation.yml"
  grep -qF "reusable-mutation.yml@${sha_new} # v0.9.1" "${repo}/.github/workflows/mutation.yml"
  ! grep -qF "${sha_old}" "${repo}/.github/workflows/mutation.yml"
  [[ "${output}" == *"kept .github/workflows/mutation.yml as the repo has it"* ]]
  [[ "${output}" == *"+      timeout-minutes: 240"* ]]
}

@test "a later adoption of unedited workflows leaves them as the template renders them" {
  adopt v0.9.0
  adopt v0.9.1
  [[ "${status}" -eq 0 ]]
  [[ "${output}" != *"kept "* ]]
  grep -qF "reusable-go.yml@${sha_new} # v0.9.1" "${repo}/.github/workflows/ci.yml"
  grep -qF "reusable-codeql.yml@${sha_new} # v0.9.1" "${repo}/.github/workflows/codeql.yml"
  grep -qF 'require github.com/lowaa/go-quality v0.9.1' "${repo}/tools/go.mod"
}

@test "files the repo owns are written only when missing" {
  printf 'our own\n' > "${repo}/CONTRIBUTING.md"
  adopt v0.9.0
  [[ "${status}" -eq 0 ]]
  [[ "$(cat "${repo}/CONTRIBUTING.md")" == "our own" ]]
  [[ -f "${repo}/CLAUDE.md" && -f "${repo}/mutation_baseline/packages.txt" ]]
}

@test "go-quality's own files are overwritten" {
  adopt v0.9.0
  printf 'edited\n' > "${repo}/test.sh"
  adopt v0.9.1
  [[ "$(cat "${repo}/test.sh")" == "$(cat "${GQ}/template/test.sh")" ]]
}

@test "a version that isn't a release tag is refused" {
  adopt v0.9
  [[ "${status}" -eq 2 ]]
  [[ "${output}" == *"is not a release tag"* ]]
}

@test "a release that doesn't exist is refused" {
  adopt v0.8.0
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *"go-quality has no tag v0.8.0"* ]]
  [[ ! -e "${repo}/test.sh" ]]
}

@test "tooling left in tools/ from before go-quality is refused" {
  mkdir -p "${repo}/tools"
  printf 'package tools\n' > "${repo}/tools/tools.go"
  adopt v0.9.0
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *"tools/tools.go"* ]]
}

@test "a go-quality reference the repin can't rewrite fails the adoption" {
  adopt v0.9.0
  sed -i "s#uses: lowaa/go-quality/\(.*\)@${sha_old} \# v0.9.0#uses: \"lowaa/go-quality/\1@${sha_old}\"#" "${repo}/.github/workflows/codeql.yml"
  grep -qF "\"lowaa/go-quality/.github/workflows/reusable-codeql.yml@${sha_old}\"" "${repo}/.github/workflows/codeql.yml"

  adopt v0.9.1
  [[ "${status}" -eq 1 ]]
  [[ "${output}" == *".github/workflows/codeql.yml: move these to v0.9.1"* ]]
}

@test "every go-quality reference on a line moves, and a mention without a pin is left alone" {
  adopt v0.9.0
  wf="${repo}/.github/workflows/extra.yml"
  printf '%s\n' "# see https://github.com/lowaa/go-quality/.github/workflows/reusable-go.yml" \
    "jobs: { a: { uses: lowaa/go-quality/.github/workflows/reusable-go.yml@${sha_old} }, b: { uses: lowaa/go-quality/.github/workflows/reusable-codeql.yml@${sha_old} } }" > "${wf}"
  # extra.yml isn't one of the template's, so give the template one to match.
  mkdir -p "${BATS_TEST_TMPDIR}/gq"
  cp -r "${GQ}/." "${BATS_TEST_TMPDIR}/gq"
  cp "${wf}" "${BATS_TEST_TMPDIR}/gq/template/.github/workflows/extra.yml"

  run bash "${BATS_TEST_TMPDIR}/gq/scripts/adopt.sh" "${repo}" v0.9.1
  [[ "${status}" -eq 0 ]]
  ! grep -qF "${sha_old}" "${wf}"
  [[ "$(grep -o "@${sha_new}" "${wf}" | wc -l)" -eq 2 ]]
  grep -qF "# see https://github.com/lowaa/go-quality/.github/workflows/reusable-go.yml" "${wf}"
}
