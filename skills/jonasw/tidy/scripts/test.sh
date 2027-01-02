#!/usr/bin/env bash
# Checks the shared library, then runs every sweep's own test.sh.
set -eu

SCRIPTS="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TEST_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/agents-tidy-lib.XXXXXX")"
trap 'rm -rf "$TEST_ROOT"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

. "$SCRIPTS/lib.sh"

# Settings: comments, spacing, ~, repeated keys, and keys of other sweeps.
cat > "$TEST_ROOT/config" <<'EOF'
# tidy settings
worktrees.root ~/Projects
worktrees.root   /srv/with space   # trailing comment
build-output.root /elsewhere
worktrees.depth
EOF
got="$(TIDY_CONFIG="$TEST_ROOT/config" config_get worktrees root)"
want="$HOME/Projects$NL/srv/with space"
[ "$got" = "$want" ] || fail "config_get worktrees root: expected '$want', got '$got'"
[ -z "$(TIDY_CONFIG="$TEST_ROOT/config" config_get worktrees depth)" ] || fail "config_get printed a key without a value"
[ -z "$(TIDY_CONFIG="$TEST_ROOT/missing" config_get worktrees root)" ] || fail "config_get read a missing file"

# Junk and noise.
is_junk sub/.DS_Store || fail "sub/.DS_Store is not junk"
is_junk "._photo.jpg" || fail "an AppleDouble file is not junk"
! is_junk src/main.go || fail "src/main.go is junk"
is_noise app/node_modules || fail "node_modules is not noise"
is_noise .DS_Store || fail "junk is not noise"
! is_noise .env || fail ".env is noise"

# Rows: empty values become "-", and tabs or newlines inside a value become spaces.
[ "$(row a "" "b	c")" = "a	-	b c" ] || fail "row: got '$(row a "" "b	c")'"

echo "tidy library: all checks passed"

for sweep_test in "$SCRIPTS"/*/test.sh; do
  /bin/bash "$sweep_test"
done
