#!/usr/bin/env bash
# Runs the scripts' bats tests with a pinned bats-core, fetched once into the
# cache and checked against its commit, so neither a machine nor CI needs
# bats installed. test.sh runs it (goquality.env's GOQUALITY_TEST_EXTRA).
# Arguments go to bats, e.g. tests/bats.sh -f repin.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

BATS_VERSION="v1.14.0"
BATS_COMMIT="eb7f42f8d608ac693d7a4b67474f6714ea68cfc5"

# Keyed by the commit, so a corrected pin never reuses an old checkout, and
# checked on every run, so a cache restored from elsewhere is too.
dir="${XDG_CACHE_HOME:-${HOME}/.cache}/go-quality/bats-core-${BATS_COMMIT}"
if [[ -x "${dir}/bin/bats" && "$(git -C "${dir}" rev-parse HEAD 2> /dev/null)" != "${BATS_COMMIT}" ]]; then
  rm -rf "${dir}"
fi
if [[ ! -x "${dir}/bin/bats" ]]; then
  mkdir -p "$(dirname "${dir}")"
  tmp="$(mktemp -d "${dir}.XXXXXX")"
  git clone -q --depth 1 --branch "${BATS_VERSION}" https://github.com/bats-core/bats-core.git "${tmp}"
  got="$(git -C "${tmp}" rev-parse HEAD)"
  if [[ "${got}" != "${BATS_COMMIT}" ]]; then
    echo "tests/bats.sh: bats-core ${BATS_VERSION} is ${got}, not the pinned ${BATS_COMMIT}" >&2
    rm -rf "${tmp}"
    exit 1
  fi
  # A concurrent run may have won the race; its checkout is as good.
  mv -T "${tmp}" "${dir}" 2> /dev/null || rm -rf "${tmp}"
fi
exec "${dir}/bin/bats" "$@" .
