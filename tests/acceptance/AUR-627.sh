#!/usr/bin/env bash
set -euo pipefail
case "${1:-all}" in all) ;; *) exit 64 ;; esac
cd "$(dirname "$0")/../.."
command -v python3 >/dev/null || exit 79
command -v git >/dev/null || exit 79
exec python3 -I -B -m unittest discover -s plugins/cve-triage -v
