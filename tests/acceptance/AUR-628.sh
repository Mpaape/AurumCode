#!/usr/bin/env bash
set -euo pipefail
command -v git >/dev/null || { echo 'Git is required for the native diff acceptance' >&2; exit 69; }
go test -tags=integration ./internal/analyzer -count=1
