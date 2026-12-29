#!/usr/bin/env bash
# Checks add-fragment.sh, then report-blocks.html in a headless browser.
# The browser part needs Node 22 and Chrome or Chromium (CHROME picks one).
set -eu
SKILL_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TEST_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/report blocks.XXXXXX")"
trap 'rm -rf "$TEST_ROOT"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }

report="$TEST_ROOT/a report.html"
printf '<!doctype html>\n<title>T</title><body>\n<p>One \\n &amp; two</p>\n<pre>&lt;/body></pre></body></html>\n' > "$report"
"$SKILL_ROOT/scripts/add-fragment.sh" "$report"
[ "$(grep -c '^<!-- report-blocks: ' "$report")" = 1 ] || fail "the fragment is not in the report"
grep -qF '<p>One \n &amp; two</p>' "$report" || fail "the report's own text changed"
[ "$(tail -n 1 "$report")" = '</body></html>' ] || fail "the fragment is not before </body>"
cp "$report" "$TEST_ROOT/once"
"$SKILL_ROOT/scripts/add-fragment.sh" "$report"
cmp -s "$report" "$TEST_ROOT/once" || fail "running it twice changed the report"
printf '<p>No body end</p>\n' > "$report"
if "$SKILL_ROOT/scripts/add-fragment.sh" "$report" 2>/dev/null; then fail "a report without </body> was accepted"; fi
[ "$(cat "$report")" = '<p>No body end</p>' ] || fail "a refused report was changed"
echo "add-fragment.sh works"

if ! command -v node >/dev/null 2>&1 || ! node -e 'process.exit(typeof WebSocket === "undefined" ? 1 : 0)'; then
  echo "SKIPPED: the browser checks need Node 22"
elif ! node -e 'import(process.argv[1]).then(b => process.exit(b.findBrowser() ? 0 : 1))' "$SKILL_ROOT/scripts/browser.mjs"; then
  echo "SKIPPED: the browser checks need Chrome or Chromium; set CHROME"
else
  node --test --test-reporter=spec "$SKILL_ROOT/scripts/test-blocks.mjs"
fi
