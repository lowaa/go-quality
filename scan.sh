#!/usr/bin/env bash
# go-quality checks itself with its own scripts: scripts/scan.sh.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
exec bash scripts/scan.sh "$@"
