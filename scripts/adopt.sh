#!/usr/bin/env bash
# Puts a repo on go-quality: copies template/ into it, pinned to a release,
# then tidies its tools/go.mod. go-quality's files (the entrypoints, the pin,
# the workflows, Dependabot) are overwritten; files the repo owns
# (.gitignore, mutation_baseline/packages.txt, CONTRIBUTING.md, CLAUDE.md)
# are only written when missing.
# Run it on a clean working tree and review the diff.
#
#   scripts/adopt.sh REPO_DIR VERSION    e.g. scripts/adopt.sh ../go-db v0.1.0
set -euo pipefail

if (($# != 2)); then
  echo "usage: adopt.sh REPO_DIR VERSION" >&2
  exit 2
fi
gq="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
repo="$(cd "$1" && pwd)"
version="$2"
[[ "${version}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || {
  echo "adopt.sh: ${version} is not a release tag (vX.Y.Z)" >&2
  exit 2
}
module="$(cd "${repo}" && GOWORK=off go list -m)"

# Anything in tools/ beyond the pin is tooling from before go-quality: it
# would go unlinted and untested, and tidy would keep its dependencies.
leftover="$(cd "${repo}" && find tools -mindepth 1 -maxdepth 1 \
  -not -name go.mod -not -name go.sum -not -name goquality.sh 2> /dev/null || true)"
if [[ -n "${leftover}" ]]; then
  printf 'adopt.sh: remove the old tooling from tools/ first (README.md, "Moving a repo onto go-quality"):\n%s\n' "${leftover}" >&2
  exit 1
fi

# The reusable workflows are pinned by the release's commit, as actions are.
# An annotated tag lists its own object first and the commit as ^{}.
sha="$(git ls-remote https://github.com/lowaa/go-quality.git "refs/tags/${version}" "refs/tags/${version}^{}" |
  awk '/\^\{\}$/ { peeled = $1 } !/\^\{\}$/ { plain = $1 } END { print peeled ? peeled : plain }')"
[[ -n "${sha}" ]] || {
  echo "adopt.sh: go-quality has no tag ${version}" >&2
  exit 1
}

owned=(.gitignore mutation_baseline/packages.txt CONTRIBUTING.md CLAUDE.md)
is_owned() { # is_owned PATH
  local o
  for o in "${owned[@]}"; do
    [[ "$1" != "${o}" ]] || return 0
  done
  return 1
}

(cd "${gq}/template" && find . -type f -print0) | while IFS= read -r -d '' f; do
  rel="${f#./}"
  dest="${repo}/${rel%.tmpl}"
  if is_owned "${rel}" && [[ -e "${dest}" ]]; then
    continue
  fi
  mkdir -p "$(dirname "${dest}")"
  sed -e "s#MODULE_PATH#${module}#g" -e "s#REPO_NAME#${module##*/}#g" -e "s/GOQUALITY_VERSION/${version}/g" -e "s/GOQUALITY_SHA/${sha}/g" \
    "${gq}/template/${rel}" > "${dest}"
  # The module cache drops the execute bit, so the source's can't be copied.
  [[ "${dest}" != *.sh ]] || chmod +x "${dest}"
done
(cd "${repo}/tools" && GOWORK=off go mod tidy)
echo "adopt.sh: ${module} is on go-quality ${version}. Next: ./test.sh, then ./quality.sh --rebaseline to start its coverage baseline." >&2
