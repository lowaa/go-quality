#!/usr/bin/env bash
# govulncheck and gitleaks; SARIF to SCAN_REPORT_DIR (default security-reports/).
# Report-only, unless goquality.env sets GOQUALITY_SCAN_FAIL_ON_FINDINGS=1.
# The script is go-quality's, at the version tools/go.mod pins.
set -euo pipefail
exec "$(dirname "${BASH_SOURCE[0]}")/tools/goquality.sh" scan "$@"
