#!/usr/bin/env bash
# PostToolUse hook: format files Claude just wrote or edited.
# Reads the hook JSON from stdin. Always exits 0; formatting is best effort
# and the pre-commit hook is the real gate.
set -u

root="${CLAUDE_PROJECT_DIR:-$(git rev-parse --show-toplevel 2>/dev/null || pwd)}"
file="$(jq -r '.tool_response.filePath // .tool_input.file_path // empty')"
[ -n "$file" ] && [ -f "$file" ] || exit 0

case "$file" in
  *.go)
    (cd "$root" && go tool goimports -local downstream -w "$file") >/dev/null 2>&1
    ;;
  "$root"/web/*.ts | "$root"/web/*.tsx | "$root"/web/*.css | "$root"/web/*.json)
    prettier="$root/web/node_modules/.bin/prettier"
    [ -x "$prettier" ] && "$prettier" --write --log-level silent "$file" >/dev/null 2>&1
    ;;
esac
exit 0
