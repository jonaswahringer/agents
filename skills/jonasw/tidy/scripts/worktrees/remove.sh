#!/usr/bin/env bash
# Removes approved worktrees one at a time. Each path is scanned again right
# before removal and skipped unless the scan still calls it garbage or review.
# Only untracked build noise is deleted by hand, and changed tracked junk such
# as a committed .DS_Store is reset to HEAD; git removes the rest, never with
# --force.
# Runs on the Bash 3.2 that ships with macOS.

set -u

usage() {
  cat <<'EOF'
Usage: remove.sh PATH...

Prints one line per path:
  removed PATH SIZE_KB  restore: git -C REPO worktree add ...
  skipped PATH  REASON
Exits 1 if any path was skipped.
EOF
}

case "${1:-}" in
  ""|-h|--help) usage; [ $# -gt 0 ]; exit $? ;;
esac

SCRIPTS="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
. "$SCRIPTS/lib.sh"
export GIT_OPTIONAL_LOCKS=0
SKIPPED=0

skip() {
  printf 'skipped %s  %s\n' "$1" "$2"
  SKIPPED=1
}

for path in "$@"; do
  if [ ! -d "$path" ]; then
    skip "$path" "not a directory"
    continue
  fi
  path="$(cd "$path" && pwd -P)"
  scan="$(/bin/bash "$SCRIPTS/worktrees/scan.sh" --exact --depth 1 "$path")"
  class="$(col_of "$scan" class "$path")"
  if [ -z "$class" ]; then
    skip "$path" "not a git checkout"
    continue
  fi
  case "$class" in
    garbage|review) ;;
    *) skip "$path" "$(col_of "$scan" mark "$path")"; continue ;;
  esac
  repo="$(col_of "$scan" repo "$path")"
  size="$(col_of "$scan" size_kb "$path")"
  restore="$(col_of "$scan" restore "$path")"

  # The scan counted every untracked entry here as build noise and every
  # changed tracked file as junk, or it would have marked the worktree unsaved.
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    entry="${line:3}"
    entry="${entry%\"}"
    entry="${entry#\"}"
    case "/$entry/" in
      */../*) skip "$path" "path leaves the worktree: $entry"; continue 2 ;;
    esac
    case "$line" in
      "?? "*) rm -rf "$path/${entry%/}" ;;
      *)
        if ! is_junk "$entry" || ! git -C "$path" checkout -q HEAD -- "$entry" 2>/dev/null; then
          skip "$path" "could not reset tracked file: $entry"
          continue 2
        fi
        ;;
    esac
  done <<EOF
$(git -C "$path" status --porcelain 2>/dev/null)
EOF

  if error="$(git -C "$repo" worktree remove "$path" 2>&1)"; then
    printf 'removed %s %s  restore: %s\n' "$path" "$size" "$restore"
  else
    skip "$path" "git refused: $(printf '%s' "$error" | head -n 1)"
  fi
done

exit "$SKIPPED"
