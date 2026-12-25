#!/usr/bin/env bash
# Lint, then go vet and go test -race over each of the repo's modules: what
# CI's test job runs. Arguments go to `go test`, e.g. -run TestFire, after
# GOQUALITY_TEST_TIMEOUT's -timeout, so a -timeout among them wins.
set -euo pipefail
# shellcheck source=SCRIPTDIR/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

bash "${GQ_DIR}/scripts/lint.sh"

for mod in "${GO_MODULES[@]}"; do
  echo "== $(module_name "${mod}"): vet and test" >&2
  (
    cd "${mod}"
    go vet ./...
    go test -race "${GO_TEST_TIMEOUT[@]}" ./... "$@"
  )
done

# A repo's tests that aren't Go, such as an e2e suite: GOQUALITY_TEST_EXTRA
# names a script, relative to the repo root, run after the Go tests.
if [[ -n "${GOQUALITY_TEST_EXTRA:-}" ]]; then
  echo "== ${GOQUALITY_TEST_EXTRA}" >&2
  bash "${REPO}/${GOQUALITY_TEST_EXTRA}"
fi
