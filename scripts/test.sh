#!/usr/bin/env bash
# Lint, then go vet and go test -race over each of the repo's modules: what
# CI's test job runs. Arguments go to `go test`, e.g. -run TestFire.
set -euo pipefail
# shellcheck source=SCRIPTDIR/lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

bash "${GQ_DIR}/scripts/lint.sh"

for mod in "${GO_MODULES[@]}"; do
  echo "== $(module_name "${mod}"): vet and test" >&2
  (
    cd "${mod}"
    go vet ./...
    go test -race ./... "$@"
  )
done
