#!/usr/bin/env bash
set -euo pipefail
case "${1:-all}" in all) ;; *) exit 64 ;; esac
cd "$(dirname "$0")/../.."
# The isolated acceptance has no .git or complete board. Check the skill's
# required metadata here and run the board pipeline in the full checkout.
awk '
  NR == 1 { if ($0 != "---") exit 1; next }
  /^---$/ { closed = 1; exit }
  /^name: aurum-review$/ { name++ }
  /^description: [^[:space:]]/ { description++ }
  END { if (!closed || name != 1 || description != 1) exit 1 }
' .agents/skills/aurum-review/SKILL.md
