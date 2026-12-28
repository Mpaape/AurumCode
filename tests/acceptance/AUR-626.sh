#!/usr/bin/env bash
set -euo pipefail
case "${1:-all}" in all|go|demo) ;; *) exit 64 ;; esac
cd "$(dirname "$0")/../.."
if [[ ${1:-all} != demo ]]; then
  command -v go >/dev/null || exit 79
  go test -buildvcs=false -count=1 -run '^(TestLearnedCeiling.*|TestPluginVerbAndHelp|TestAUR619PublishingDeniedReachesTheOperator|TestAUR572SubcommandHelpListsEveryDeclaredFlag|TestAUR622.*|TestAUR623.*)$' ./internal/review ./internal/plugin ./cmd/aurumcode
fi
if [[ ${1:-all} != go ]]; then
  command -v git >/dev/null || exit 79
  command -v python3 >/dev/null || exit 79
  python3 -I -B tests/demo/test_review_examples.py
fi
