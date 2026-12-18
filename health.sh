#!/usr/bin/env bash
# go-quality reports on itself with its own scripts: scripts/health.sh.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
exec bash scripts/health.sh "$@"
