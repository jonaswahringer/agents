#!/usr/bin/env bash

set -eu

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TEST_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/agents-test.XXXXXX")"
TEST_HOME="$TEST_ROOT/home"

# The canaries below are written into the real working tree, so they have to be
# removed however the script ends, including when install.sh itself fails.
CANARY_DIR="$ROOT/tools/comms"

cleanup() {
  rm -rf "$TEST_ROOT"
  [ -d "$CANARY_DIR" ] && rm -f "$CANARY_DIR"/canary*
  return 0
}
trap cleanup EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

assert_file() {
  [[ -f "$1" ]] || fail "expected file $1"
}

assert_link() {
  [[ -L "$1" ]] || fail "expected link $1"
}

assert_missing() {
  [[ ! -e "$1" && ! -L "$1" ]] || fail "expected $1 to be absent"
}

assert_contains() {
  grep -Fq "$2" "$1" || fail "expected $1 to contain: $2"
}

assert_not_contains() {
  if grep -Fq "$2" "$1"; then
    fail "expected $1 not to contain: $2"
  fi
}

mkdir -p "$TEST_HOME/.claude" "$TEST_HOME/.codex"
printf '<!-- Managed by agents. Run `agents configure` to regenerate this file. -->\n\nOld generated Claude config.\n' > "$TEST_HOME/.claude/CLAUDE.md"
printf 'old local instructions\n' > "$TEST_HOME/.codex/AGENTS.md"

# These would lead the installer out of the test home. GitHub's Linux runners
# set the first one.
unset XDG_CONFIG_HOME XDG_STATE_HOME XDG_CACHE_HOME AGENTS_CONFIG_DIR AGENTS_HOME \
  AGENTS_BIN_DIR AGENTS_INSTALL_DIR CLAUDE_HOME CODEX_HOME
export HOME="$TEST_HOME"
export AGENTS_SOURCE_DIR="$ROOT"
export AGENTS_PROFILE_ABOUT_ME="I build developer tools."
export AGENTS_PROFILE_MACHINE="This MacBook is used for local development."
export AGENTS_PROFILE_NETWORK="Services on another machine are not reachable through this machine's localhost."
export AGENTS_PROFILE_SYNC="Push changes, then pull them on the machine that runs the service."
export AGENTS_PROFILE_TOOLING="Use zsh, Git, and the package manager already used by each project."

# A local install copies the working tree. Anything git ignores is local state
# — node_modules, databases, the comms API key — and must never reach the
# snapshot, including names git would C-quote.
CANARY_NAMES=("canary-ignored.log" "canary-dätä.log" "canary spaced.log")
if [ -d "$CANARY_DIR" ]; then
  for canary in "${CANARY_NAMES[@]}"; do
    : > "$CANARY_DIR/$canary"
  done
fi

"$ROOT/install.sh" --all --force >/dev/null

if [ -d "$CANARY_DIR" ]; then
  for canary in "${CANARY_NAMES[@]}"; do
    if [ -e "$TEST_HOME/.local/share/agents/source/tools/comms/$canary" ]; then
      fail "the installed snapshot contains an ignored file: $canary"
    fi
  done
  assert_file "$TEST_HOME/.local/share/agents/source/tools/comms/server.js"
fi

AGENTS="$TEST_HOME/.local/bin/agents"
assert_link "$AGENTS"
assert_file "$TEST_HOME/.agents/AGENTS.md"
assert_link "$TEST_HOME/.claude/CLAUDE.md"
assert_link "$TEST_HOME/.codex/AGENTS.md"
assert_file "$TEST_HOME/.claude/CLAUDE.md.backup-"* 2>/dev/null || fail "expected the managed Claude config to be backed up"
assert_file "$TEST_HOME/.codex/AGENTS.md.backup-"* 2>/dev/null || fail "expected the old Codex config to be backed up"
assert_contains "$TEST_HOME/.agents/AGENTS.md" "I build developer tools."
assert_contains "$TEST_HOME/.agents/AGENTS.md" 'Apply the `nice` skill to every user-facing response.'
assert_contains "$TEST_HOME/.agents/AGENTS.md" 'When you need user input, use the available user-input tool. Use an asynchronous tool when useful work can continue while waiting. If the answer is required before proceeding, wait for it before doing dependent work. If no user-input tool is available, ask in chat.'
assert_not_contains "$TEST_HOME/.agents/AGENTS.md" 'Apply the `unslop` skill to every response'

# Doctor checks the generated config still carries the template instructions and
# the configured answers. Personal additions are fine; removed lines are not.
"$AGENTS" doctor > "$TEST_ROOT/config-doctor.txt" || fail "doctor should pass on a fresh install"
assert_contains "$TEST_ROOT/config-doctor.txt" "contains the template instructions and the configured answers"
grep -v "I build developer tools." "$TEST_HOME/.agents/AGENTS.md" > "$TEST_HOME/.agents/AGENTS.md.tmp"
mv "$TEST_HOME/.agents/AGENTS.md.tmp" "$TEST_HOME/.agents/AGENTS.md"
if "$AGENTS" doctor > "$TEST_ROOT/stale-doctor.txt"; then
  fail "doctor should fail when a configured answer is missing from the config"
fi
assert_contains "$TEST_ROOT/stale-doctor.txt" "stale"
assert_contains "$TEST_ROOT/stale-doctor.txt" "I build developer tools."
printf 'I build developer tools.\n' >> "$TEST_HOME/.agents/AGENTS.md"
"$AGENTS" doctor >/dev/null || fail "doctor should pass once the configured answer is back"

for skill in nice commit goals work-smart-not-hard; do
  assert_link "$TEST_HOME/.agents/skills/$skill"
  assert_link "$TEST_HOME/.claude/skills/$skill"
  assert_link "$TEST_HOME/.codex/skills/$skill"
done

# The source reports show paths relative to home, and call out a broken link on
# its own line instead of hiding it in the table.
"$AGENTS" source > "$TEST_ROOT/source.txt"
assert_contains "$TEST_ROOT/source.txt" "~/.local/share/agents/source"
assert_contains "$TEST_ROOT/source.txt" "~/.local/bin/agents  →  ~/.local/share/agents/source/tools/agents-cli/agents-cli"
assert_contains "$TEST_ROOT/source.txt" "~/.claude/CLAUDE.md  →  ~/.agents/AGENTS.md"
assert_contains "$TEST_ROOT/source.txt" "shared file, generated by agents"
"$AGENTS" skills source > "$TEST_ROOT/skills-source.txt"
assert_contains "$TEST_ROOT/skills-source.txt" "~/.local/share/agents/source/skills"
assert_contains "$TEST_ROOT/skills-source.txt" "→  jonasw/commit"
assert_not_contains "$TEST_ROOT/skills-source.txt" "!"
rm "$TEST_HOME/.codex/skills/commit"
"$AGENTS" skills source > "$TEST_ROOT/skills-source-broken.txt"
assert_contains "$TEST_ROOT/skills-source-broken.txt" "! ~/.codex/skills/commit is missing"
ln -s "$TEST_HOME/.agents/skills/commit" "$TEST_HOME/.codex/skills/commit"
"$AGENTS" doctor --verbose > "$TEST_ROOT/verbose-doctor.txt" || fail "verbose doctor should pass on a fresh install"
assert_contains "$TEST_ROOT/verbose-doctor.txt" "Global instructions"
assert_contains "$TEST_ROOT/verbose-doctor.txt" "Skill links"
if "$AGENTS" doctor --bogus >/dev/null 2>&1; then
  fail "doctor should reject an unknown option"
fi

MENU="$TEST_ROOT/menu.txt"
"$AGENTS" _menu_snapshot > "$MENU"
assert_contains "$MENU" "[x] Skills"
assert_contains "$MENU" "      [x] jonasw"
assert_contains "$MENU" "          [x] nice"

awk '
  $0 == "## User input" { next }
  $0 == "When you need user input, use the available user-input tool. Use an asynchronous tool when useful work can continue while waiting. If the answer is required before proceeding, wait for it before doing dependent work. If no user-input tool is available, ask in chat." { next }
  $0 == "Apply the `nice` skill to every user-facing response." {
    print "Apply the `unslop` skill to every response you write. Before sending any user-facing text, follow its process to strip AI-writing patterns and keep a human voice."
    next
  }
  $0 ~ /^Write top-down: / {
    print "Lead with the outcome, use plain words, and honestly report failed, skipped, or unverified checks. Do not invent missing requirements."
    next
  }
  $0 == "Use plain words, and honestly report failed, skipped, or unverified checks. Do not invent missing requirements." { next }
  { print }
' "$TEST_HOME/.agents/AGENTS.md" > "$TEST_HOME/.agents/AGENTS.md.tmp"
mv "$TEST_HOME/.agents/AGENTS.md.tmp" "$TEST_HOME/.agents/AGENTS.md"
printf '\nA personal line that updates must preserve.\n' >> "$TEST_HOME/.agents/AGENTS.md"
"$AGENTS" update >/dev/null
assert_contains "$TEST_HOME/.agents/AGENTS.md" "A personal line that updates must preserve."
assert_contains "$TEST_HOME/.agents/AGENTS.md" 'Apply the `nice` skill to every user-facing response.'
assert_contains "$TEST_HOME/.agents/AGENTS.md" 'Write top-down: the outcome in the first line, then a short overview, then detail only as deep as I need.'
assert_contains "$TEST_HOME/.agents/AGENTS.md" 'Use plain words, and honestly report failed, skipped, or unverified checks. Do not invent missing requirements.'
assert_not_contains "$TEST_HOME/.agents/AGENTS.md" 'Lead with the outcome, use plain words'
"$AGENTS" doctor >/dev/null || fail "doctor should pass after update migrates the response instructions"
assert_contains "$TEST_HOME/.agents/AGENTS.md" 'When you need user input, use the available user-input tool. Use an asynchronous tool when useful work can continue while waiting. If the answer is required before proceeding, wait for it before doing dependent work. If no user-input tool is available, ask in chat.'
assert_not_contains "$TEST_HOME/.agents/AGENTS.md" 'Apply the `unslop` skill to every response'

# Branch archives may be cached even though update says it is downloading. A
# fresh update request must not reuse an older response for the same branch URL.
UPDATE_FIXTURE="$TEST_ROOT/update-fixture"
UPDATE_HOME="$TEST_ROOT/update-home"
mkdir -p "$UPDATE_FIXTURE/cached/agents-main" "$UPDATE_FIXTURE/latest/agents-main" "$UPDATE_FIXTURE/bin"
tar -C "$ROOT" --exclude=.git --exclude=tools/usage/__pycache__ -cf - . | tar -C "$UPDATE_FIXTURE/cached/agents-main" -xf -
tar -C "$ROOT" --exclude=.git --exclude=tools/usage/__pycache__ -cf - . | tar -C "$UPDATE_FIXTURE/latest/agents-main" -xf -
printf 'cached\n' > "$UPDATE_FIXTURE/cached/agents-main/update-version"
printf 'latest\n' > "$UPDATE_FIXTURE/latest/agents-main/update-version"
tar -C "$UPDATE_FIXTURE/cached" -czf "$UPDATE_FIXTURE/cached.tar.gz" agents-main
tar -C "$UPDATE_FIXTURE/latest" -czf "$UPDATE_FIXTURE/latest.tar.gz" agents-main
cp "$ROOT/tests/fake-update-curl.sh" "$UPDATE_FIXTURE/bin/curl"
chmod +x "$UPDATE_FIXTURE/bin/curl"
HOME="$UPDATE_HOME" AGENTS_SOURCE_DIR="$UPDATE_FIXTURE/cached/agents-main" \
  "$UPDATE_FIXTURE/cached/agents-main/install.sh" --skills nice --no-config >/dev/null
PATH="$UPDATE_FIXTURE/bin:$PATH" \
FAKE_UPDATE_INSTALLER="$ROOT/setup/install.sh" \
FAKE_UPDATE_CACHED_ARCHIVE="$UPDATE_FIXTURE/cached.tar.gz" \
FAKE_UPDATE_LATEST_ARCHIVE="$UPDATE_FIXTURE/latest.tar.gz" \
AGENTS_SOURCE_DIR= \
HOME="$UPDATE_HOME" "$UPDATE_HOME/.local/bin/agents" update > "$UPDATE_FIXTURE/output.txt"
assert_contains "$UPDATE_HOME/.local/share/agents/source/update-version" "latest"
assert_contains "$UPDATE_FIXTURE/output.txt" "Updating agents..."

"$AGENTS" skills --none >/dev/null
for skill in commit goals work-smart-not-hard; do
  assert_missing "$TEST_HOME/.agents/skills/$skill"
  assert_missing "$TEST_HOME/.claude/skills/$skill"
  assert_missing "$TEST_HOME/.codex/skills/$skill"
done
assert_link "$TEST_HOME/.agents/skills/nice"
assert_link "$TEST_HOME/.claude/skills/nice"
assert_link "$TEST_HOME/.codex/skills/nice"

"$ROOT/install.sh" --skills nice --no-config >/dev/null
"$AGENTS" _menu_snapshot > "$MENU"
assert_contains "$MENU" "[-] Skills"
assert_contains "$MENU" "      [-] jonasw"
assert_contains "$MENU" "          [x] nice"
assert_contains "$MENU" "          [ ] commit"

# A folder name selects every skill in it, and a saved bare name still resolves.
"$ROOT/install.sh" --skills jonasw --no-config >/dev/null
"$AGENTS" _menu_snapshot > "$MENU"
assert_contains "$MENU" "      [x] jonasw"
assert_contains "$MENU" "      [ ] mattp"
for skill in nice commit goals work-smart-not-hard; do
  assert_link "$TEST_HOME/.agents/skills/$skill"
done
assert_missing "$TEST_HOME/.agents/skills/teach"

"$ROOT/install.sh" --skills mattp/teach --no-config >/dev/null
assert_link "$TEST_HOME/.agents/skills/teach"
assert_missing "$TEST_HOME/.agents/skills/commit"

# Adding one skill preserves the profile and every previous selection.
cp -R "$TEST_HOME/.config/agents/profile" "$TEST_ROOT/profile-before-add"
cp "$TEST_HOME/.config/agents/global-config" "$TEST_ROOT/global-before-add"
"$AGENTS" skills add jonasw/commit >/dev/null
assert_link "$TEST_HOME/.agents/skills/teach"
assert_link "$TEST_HOME/.agents/skills/commit"
assert_contains "$TEST_HOME/.config/agents/selected-skills" "mattp/teach"
assert_contains "$TEST_HOME/.config/agents/selected-skills" "jonasw/commit"
cmp "$TEST_ROOT/global-before-add" "$TEST_HOME/.config/agents/global-config" || fail "add changed global config state"
diff -r "$TEST_ROOT/profile-before-add" "$TEST_HOME/.config/agents/profile" || fail "add changed private profile answers"
cp "$TEST_HOME/.config/agents/selected-skills" "$TEST_ROOT/selection-after-add"
"$AGENTS" skills add jonasw/commit >/dev/null
cmp "$TEST_ROOT/selection-after-add" "$TEST_HOME/.config/agents/selected-skills" || fail "add should be idempotent"
if "$AGENTS" skills add missing > "$TEST_ROOT/add-missing.txt" 2>&1; then
  fail "add should reject unknown skills"
fi
cmp "$TEST_ROOT/selection-after-add" "$TEST_HOME/.config/agents/selected-skills" || fail "failed add changed selections"

# Two folders ship a skill called "teach". Each installs as FOLDER-teach, and
# "teach" becomes a generated pointer that lists both.
INSTALLED_ROOT="$(cd "$TEST_HOME/.local/share/agents/source" && pwd)"
"$AGENTS" skills add pstack/teach >/dev/null
assert_contains "$TEST_HOME/.config/agents/selected-skills" "mattp/teach"
assert_contains "$TEST_HOME/.config/agents/selected-skills" "pstack/teach"
for folder in mattp pstack; do
  alias="$TEST_HOME/.agents/skills/$folder-teach"
  assert_file "$alias/.agents-generated"
  grep -qx "name: $folder-teach" "$alias/SKILL.md" || fail "$folder-teach should carry its new name"
  for target in .claude .codex; do
    [[ "$(readlink "$TEST_HOME/$target/skills/$folder-teach")" == "$alias" ]] || fail "$target should link $folder-teach"
  done
done
[[ "$(readlink "$TEST_HOME/.agents/skills/mattp-teach/GLOSSARY-FORMAT.md")" == "$INSTALLED_ROOT/skills/mattp/teach/GLOSSARY-FORMAT.md" ]] || fail "an alias should link the source skill's other files"
cmp -s <(grep -v '^name:' "$INSTALLED_ROOT/skills/pstack/teach/SKILL.md") <(grep -v '^name:' "$TEST_HOME/.agents/skills/pstack-teach/SKILL.md") || fail "an alias should only change the skill name"
grep -qx "name: teach" "$TEST_HOME/.agents/skills/teach/SKILL.md" || fail "the pointer should keep the plain name"
assert_contains "$TEST_HOME/.agents/skills/teach/SKILL.md" '`mattp-teach` (mattp, only the user starts it)'
assert_contains "$TEST_HOME/.agents/skills/teach/SKILL.md" '`pstack-teach` (pstack, only the user starts it)'
grep -qx "disable-model-invocation: true" "$TEST_HOME/.agents/skills/teach/SKILL.md" || fail "a pointer to user-only skills should be user-only"
[[ "$(readlink "$TEST_HOME/.claude/skills/teach")" == "$TEST_HOME/.agents/skills/teach" ]] || fail "claude should link the pointer"
"$AGENTS" skills add mattp/tdd >/dev/null
"$AGENTS" skills add pstack/tdd >/dev/null
assert_not_contains "$TEST_HOME/.agents/skills/tdd/SKILL.md" "disable-model-invocation"
"$AGENTS" doctor > "$TEST_ROOT/doctor.txt"
assert_contains "$TEST_ROOT/doctor.txt" "ok  mattp/teach as mattp-teach"
assert_contains "$TEST_ROOT/doctor.txt" "ok  pstack/teach as pstack-teach"
assert_contains "$TEST_ROOT/doctor.txt" "ok  teach, which lists mattp-teach pstack-teach"
"$AGENTS" skills source > "$TEST_ROOT/skills-source.txt"
assert_contains "$TEST_ROOT/skills-source.txt" "lists mattp-teach, pstack-teach"

# A hand-edited generated file is reported, and the next install rebuilds it.
printf 'edited\n' >> "$TEST_HOME/.agents/skills/teach/SKILL.md"
if "$AGENTS" doctor > "$TEST_ROOT/doctor-stale.txt"; then
  fail "doctor should fail on a stale pointer"
fi
assert_contains "$TEST_ROOT/doctor-stale.txt" "stale  teach, which lists mattp-teach pstack-teach"
"$AGENTS" skills add pstack/teach >/dev/null
"$AGENTS" doctor >/dev/null || fail "reinstalling should rebuild the stale pointer"

# Once only one folder ships the name again, the plain link comes back and the
# generated folders go away. A folder agents did not write is never touched.
mkdir -p "$TEST_HOME/.agents/skills/pstack-tdd-notes"
grep -v '^pstack/' "$TEST_HOME/.config/agents/selected-skills" > "$TEST_ROOT/without-pstack"
"$AGENTS" skills --none >/dev/null
while IFS= read -r skill; do "$AGENTS" skills add "$skill" >/dev/null; done < "$TEST_ROOT/without-pstack"
[[ "$(readlink "$TEST_HOME/.agents/skills/teach")" == "$INSTALLED_ROOT/skills/mattp/teach" ]] || fail "teach should link mattp/teach again"
for name in mattp-teach pstack-teach mattp-tdd pstack-tdd; do
  assert_missing "$TEST_HOME/.agents/skills/$name"
  assert_missing "$TEST_HOME/.claude/skills/$name"
done
[[ -d "$TEST_HOME/.agents/skills/pstack-tdd-notes" ]] || fail "an unrelated folder should be kept"
rmdir "$TEST_HOME/.agents/skills/pstack-tdd-notes"

# A folder the user made where an alias belongs is kept without --force.
mkdir -p "$TEST_HOME/.agents/skills/pstack-teach"
"$AGENTS" skills add pstack/teach >/dev/null 2> "$TEST_ROOT/alias-kept.txt"
assert_contains "$TEST_ROOT/alias-kept.txt" "something else is already there"
assert_missing "$TEST_HOME/.agents/skills/pstack-teach/SKILL.md"
assert_missing "$TEST_HOME/.claude/skills/pstack-teach"
rmdir "$TEST_HOME/.agents/skills/pstack-teach"
"$AGENTS" skills --all >/dev/null
"$AGENTS" doctor > "$TEST_ROOT/doctor.txt"
assert_contains "$TEST_ROOT/doctor.txt" "ok  pstack/teach as pstack-teach"

NO_CONFIG_HOME="$TEST_ROOT/no-config-home"
HOME="$NO_CONFIG_HOME" "$ROOT/install.sh" --skills nice --no-config >/dev/null
HOME="$NO_CONFIG_HOME" "$NO_CONFIG_HOME/.local/bin/agents" doctor > "$TEST_ROOT/no-config-doctor.txt"
assert_contains "$TEST_ROOT/no-config-doctor.txt" "skip  global config was not selected"

INVALID_SOURCE="$TEST_ROOT/invalid-source"
INVALID_HOME="$TEST_ROOT/invalid-home"
mkdir -p "$INVALID_SOURCE" "$INVALID_SOURCE/skills/test/broken"
tar -C "$ROOT" --exclude=.git --exclude=tools/usage/__pycache__ -cf - . | tar -C "$INVALID_SOURCE" -xf -
cat > "$INVALID_SOURCE/skills/test/broken/SKILL.md" <<'EOF'
---
name: broken
description: "unterminated
---

# Broken
EOF
if HOME="$INVALID_HOME" AGENTS_SOURCE_DIR="$INVALID_SOURCE" \
  "$INVALID_SOURCE/install.sh" --skills broken --no-config >/dev/null 2> "$TEST_ROOT/invalid-skill.txt"; then
  fail "installation should reject invalid skill metadata"
fi
assert_contains "$TEST_ROOT/invalid-skill.txt" "description must be a valid non-empty string"
cat > "$INVALID_SOURCE/skills/test/broken/SKILL.md" <<'EOF'
---
name: broken
description: "" # an empty string is still invalid
---

# Broken
EOF
if HOME="$INVALID_HOME" AGENTS_SOURCE_DIR="$INVALID_SOURCE" \
  "$INVALID_SOURCE/install.sh" --skills broken --no-config >/dev/null 2> "$TEST_ROOT/empty-skill-description.txt"; then
  fail "installation should reject an empty commented description"
fi
assert_contains "$TEST_ROOT/empty-skill-description.txt" "description must be a valid non-empty string"
cat > "$INVALID_SOURCE/skills/test/broken/SKILL.md" <<'EOF'
---
name: wrong-name
description: This metadata should also be rejected.
---

# Broken
EOF
if HOME="$INVALID_HOME" AGENTS_SOURCE_DIR="$INVALID_SOURCE" \
  "$INVALID_SOURCE/install.sh" --skills broken --no-config >/dev/null 2> "$TEST_ROOT/invalid-skill-name.txt"; then
  fail "installation should reject a skill name that differs from its directory"
fi
assert_contains "$TEST_ROOT/invalid-skill-name.txt" "name must match its directory: broken"
cat > "$INVALID_SOURCE/skills/test/broken/SKILL.md" <<'EOF'
---
name: broken
description: "A valid quoted description." # an allowed YAML comment
---

# Valid
EOF
COMMENTED_HOME="$TEST_ROOT/commented-home"
HOME="$COMMENTED_HOME" AGENTS_SOURCE_DIR="$INVALID_SOURCE" \
  "$INVALID_SOURCE/install.sh" --skills broken --no-config >/dev/null
assert_link "$COMMENTED_HOME/.agents/skills/broken"
cat > "$INVALID_SOURCE/skills/test/broken/SKILL.md" <<'EOF'
---
name: broken
description: '''Twas useful' # a valid escaped leading apostrophe
---

# Valid
EOF
SINGLE_QUOTED_HOME="$TEST_ROOT/single-quoted-home"
HOME="$SINGLE_QUOTED_HOME" AGENTS_SOURCE_DIR="$INVALID_SOURCE" \
  "$INVALID_SOURCE/install.sh" --skills broken --no-config >/dev/null
assert_link "$SINGLE_QUOTED_HOME/.agents/skills/broken"

REQUIRED_NICE_HOME="$TEST_ROOT/required-nice-home"
HOME="$REQUIRED_NICE_HOME" "$ROOT/install.sh" --skills commit >/dev/null
assert_link "$REQUIRED_NICE_HOME/.agents/skills/nice"
assert_link "$REQUIRED_NICE_HOME/.claude/skills/nice"
assert_link "$REQUIRED_NICE_HOME/.codex/skills/nice"
assert_contains "$REQUIRED_NICE_HOME/.config/agents/selected-skills" "jonasw/nice"

DEDUP_HOME="$TEST_ROOT/dedup-home"
HOME="$DEDUP_HOME" "$ROOT/install.sh" --all --force >/dev/null
rm "$DEDUP_HOME/.claude/CLAUDE.md"
cp "$DEDUP_HOME/.agents/AGENTS.md" "$DEDUP_HOME/.claude/CLAUDE.md"
HOME="$DEDUP_HOME" "$DEDUP_HOME/.local/bin/agents" update >/dev/null
assert_link "$DEDUP_HOME/.claude/CLAUDE.md"
if find "$DEDUP_HOME/.claude" -maxdepth 1 -name 'CLAUDE.md.backup-*' | grep -q .; then
  fail "a byte-for-byte duplicate should not create a backup"
fi

ln -s "$DEDUP_HOME/.agents/AGENTS.md" "$DEDUP_HOME/shared-global-config"
rm "$DEDUP_HOME/.claude/CLAUDE.md"
ln -s ../shared-global-config "$DEDUP_HOME/.claude/CLAUDE.md"
HOME="$DEDUP_HOME" "$DEDUP_HOME/.local/bin/agents" update >/dev/null
[[ "$(readlink "$DEDUP_HOME/.claude/CLAUDE.md")" == "../shared-global-config" ]] || fail "an equivalent relative link should be kept"

CONFLICT_HOME="$TEST_ROOT/conflict-home"
mkdir -p "$CONFLICT_HOME/.claude" "$CONFLICT_HOME/.codex"
printf 'Claude-only instructions.\n' > "$CONFLICT_HOME/.claude/CLAUDE.md"
ln -s "$CONFLICT_HOME/missing-config" "$CONFLICT_HOME/.codex/AGENTS.md"
HOME="$CONFLICT_HOME" "$ROOT/install.sh" --all >/dev/null 2> "$TEST_ROOT/conflicts.txt"
assert_contains "$CONFLICT_HOME/.claude/CLAUDE.md" "Claude-only instructions."
[[ "$(readlink "$CONFLICT_HOME/.codex/AGENTS.md")" == "$CONFLICT_HOME/missing-config" ]] || fail "a conflicting broken link should be kept"
if HOME="$CONFLICT_HOME" "$CONFLICT_HOME/.local/bin/agents" doctor >/dev/null; then
  fail "doctor should report separate config files as conflicts"
fi
HOME="$CONFLICT_HOME" "$CONFLICT_HOME/.local/bin/agents" configure --non-interactive --force >/dev/null
assert_link "$CONFLICT_HOME/.claude/CLAUDE.md"
assert_link "$CONFLICT_HOME/.codex/AGENTS.md"
assert_file "$CONFLICT_HOME/.claude/CLAUDE.md.backup-"*
assert_link "$CONFLICT_HOME/.codex/AGENTS.md.backup-"*

DIRECTORY_HOME="$TEST_ROOT/directory-home"
mkdir -p "$DIRECTORY_HOME/.claude/CLAUDE.md"
if HOME="$DIRECTORY_HOME" "$ROOT/install.sh" --all --force >/dev/null 2> "$TEST_ROOT/directory-error.txt"; then
  fail "a config directory conflict should stop installation"
fi
[[ -d "$DIRECTORY_HOME/.claude/CLAUDE.md" ]] || fail "the conflicting directory should be preserved"
assert_contains "$TEST_ROOT/directory-error.txt" "is a directory"

CANONICAL_HOME="$TEST_ROOT/canonical-home"
mkdir -p "$CANONICAL_HOME/.agents"
printf 'My existing canonical instructions.\n' > "$CANONICAL_HOME/.agents/AGENTS.md"
HOME="$CANONICAL_HOME" "$ROOT/install.sh" --all >/dev/null 2> "$TEST_ROOT/canonical-conflict.txt"
assert_contains "$CANONICAL_HOME/.agents/AGENTS.md" "My existing canonical instructions."
assert_link "$CANONICAL_HOME/.claude/CLAUDE.md"
assert_link "$CANONICAL_HOME/.codex/AGENTS.md"
HOME="$CANONICAL_HOME" "$CANONICAL_HOME/.local/bin/agents" doctor > "$TEST_ROOT/canonical-doctor.txt"
assert_contains "$TEST_ROOT/canonical-doctor.txt" "holds separate instructions, so the template check does not apply"

# A saved name from before the nice skill was renamed migrates, and all managed
# links under the old name are removed without changing other selections.
MIGRATE_HOME="$TEST_ROOT/migrate-home"
HOME="$MIGRATE_HOME" "$ROOT/install.sh" --skills nice --no-config >/dev/null
MIGRATE_ROOT="$(cd "$MIGRATE_HOME/.local/share/agents/source" && pwd)"
printf 'nice-to-read\n' > "$MIGRATE_HOME/.config/agents/selected-skills"
rm "$MIGRATE_HOME/.agents/skills/nice"
rm "$MIGRATE_HOME/.claude/skills/nice"
rm "$MIGRATE_HOME/.codex/skills/nice"
ln -s "$MIGRATE_ROOT/skills/jonasw/nice-to-read" "$MIGRATE_HOME/.agents/skills/nice-to-read"
ln -s "$MIGRATE_HOME/.agents/skills/nice-to-read" "$MIGRATE_HOME/.claude/skills/nice-to-read"
ln -s "$MIGRATE_HOME/.agents/skills/nice-to-read" "$MIGRATE_HOME/.codex/skills/nice-to-read"
HOME="$MIGRATE_HOME" "$MIGRATE_HOME/.local/bin/agents" update > "$TEST_ROOT/update.txt"
assert_missing "$MIGRATE_HOME/.agents/skills/nice-to-read"
assert_missing "$MIGRATE_HOME/.claude/skills/nice-to-read"
assert_missing "$MIGRATE_HOME/.codex/skills/nice-to-read"
assert_link "$MIGRATE_HOME/.agents/skills/nice"
assert_link "$MIGRATE_HOME/.claude/skills/nice"
assert_link "$MIGRATE_HOME/.codex/skills/nice"
assert_contains "$MIGRATE_HOME/.config/agents/selected-skills" "jonasw/nice"

# canvas replaced c4-explorer. Selections saved under either of its folders move to
# canvas, and the links to the old skill go away.
for old_folder in minj jonasw; do
  printf 'jonasw/nice\n%s/c4-explorer\n' "$old_folder" > "$MIGRATE_HOME/.config/agents/selected-skills"
  rm -f "$MIGRATE_HOME/.agents/skills/canvas" "$MIGRATE_HOME/.claude/skills/canvas" "$MIGRATE_HOME/.codex/skills/canvas"
  ln -s "$MIGRATE_ROOT/skills/$old_folder/c4-explorer" "$MIGRATE_HOME/.agents/skills/c4-explorer"
  ln -s "$MIGRATE_HOME/.agents/skills/c4-explorer" "$MIGRATE_HOME/.claude/skills/c4-explorer"
  ln -s "$MIGRATE_HOME/.agents/skills/c4-explorer" "$MIGRATE_HOME/.codex/skills/c4-explorer"
  HOME="$MIGRATE_HOME" "$MIGRATE_HOME/.local/bin/agents" update > "$TEST_ROOT/c4-update.txt"
  assert_contains "$MIGRATE_HOME/.config/agents/selected-skills" "jonasw/nice"
  assert_contains "$MIGRATE_HOME/.config/agents/selected-skills" "jonasw/canvas"
  assert_not_contains "$MIGRATE_HOME/.config/agents/selected-skills" "c4-explorer"
  for agent_folder in .agents .claude .codex; do
    assert_missing "$MIGRATE_HOME/$agent_folder/skills/c4-explorer"
    assert_link "$MIGRATE_HOME/$agent_folder/skills/canvas"
  done
done
[[ "$(readlink "$MIGRATE_HOME/.agents/skills/canvas")" == "$MIGRATE_ROOT/skills/jonasw/canvas" ]] || fail "canvas link should point to jonasw"
HOME="$MIGRATE_HOME" "$MIGRATE_HOME/.local/bin/agents" _menu_snapshot > "$TEST_ROOT/c4-menu.txt"
assert_contains "$TEST_ROOT/c4-menu.txt" "[x] canvas"
assert_not_contains "$TEST_ROOT/c4-menu.txt" "[ ] minj"
assert_not_contains "$TEST_ROOT/c4-menu.txt" "[x] minj"

# An update says how many skills it left out, so a new folder does not arrive silently.
assert_contains "$TEST_ROOT/update.txt" "more skills are available. Run 'agents skills' to choose them."
if ! HOME="$MIGRATE_HOME" "$MIGRATE_HOME/.local/bin/agents" update --bogus 2>/dev/null; then
  :
else
  fail "update should reject an unknown option instead of ignoring it"
fi
HOME="$MIGRATE_HOME" "$MIGRATE_HOME/.local/bin/agents" skills --all >/dev/null 2>&1
HOME="$MIGRATE_HOME" "$MIGRATE_HOME/.local/bin/agents" update 2>/dev/null > "$TEST_ROOT/update-all.txt"
if grep -q "more skills are available" "$TEST_ROOT/update-all.txt"; then
  fail "update should stay quiet when every skill is selected"
fi

echo "PASS: installer, skill folders, deduplication, conflicts, and migrations"
python3 "$ROOT/tests/test_usage.py"
python3 "$ROOT/tests/test_skills_sync.py"
python3 "$ROOT/tests/test_skill_menu.py"
python3 "$ROOT/tests/test_layout_migration.py"
/bin/bash "$ROOT/tests/test_furnace_install.sh"
