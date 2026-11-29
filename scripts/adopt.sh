#!/usr/bin/env bash
# Puts a repo on go-quality: copies template/ into it, pinned to a release,
# then tidies its tools/go.mod. Files the repo already has are overwritten,
# so run it on a clean working tree and review the diff.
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
name="$(basename "${repo}")"
# The reusable workflows are pinned by the release's commit, as actions are.
sha="$(git ls-remote https://github.com/lowaa/go-quality.git "refs/tags/${version}^{}" "refs/tags/${version}" | awk 'NR == 1 { print $1 }')"
[[ -n "${sha}" ]] || {
  echo "adopt.sh: go-quality has no tag ${version}" >&2
  exit 1
}

(cd "${gq}/template" && find . -type f -print0) | while IFS= read -r -d '' f; do
  dest="${repo}/${f#./}"
  dest="${dest%.tmpl}"
  mkdir -p "$(dirname "${dest}")"
  sed -e "s/REPO_NAME/${name}/g" -e "s/GOQUALITY_VERSION/${version}/g" -e "s/GOQUALITY_SHA/${sha}/g" \
    "${gq}/template/${f#./}" > "${dest}"
  [[ ! -x "${gq}/template/${f#./}" ]] || chmod +x "${dest}"
done
(cd "${repo}/tools" && GOWORK=off go mod tidy)
echo "adopt.sh: ${name} is on go-quality ${version}. Next: ./test.sh, then ./quality.sh --rebaseline to start its coverage baseline." >&2
