#!/usr/bin/env bash
# Puts a fragment of this skill into a finished report, right before </body>.
# A copy that is already there is replaced, so running it again updates it.
#
# Usage: add-fragment.sh <report.html> [fragment.html]
#   fragment  defaults to report-blocks.html; must start with <!-- name: ... -->
#             and end with <!-- /name -->
set -eu

[ "$#" -ge 1 ] && [ "$#" -le 2 ] || { echo "usage: add-fragment.sh <report.html> [fragment.html]" >&2; exit 2; }
report="$1"
fragment="${2:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/report-blocks.html}"
for file in "$report" "$fragment"; do
  [ -f "$file" ] || { echo "add-fragment.sh: no such file: $file" >&2; exit 2; }
done
name="$(sed -n '1s/^<!-- \([a-z-]*\):.*/\1/p' "$fragment")"
[ -n "$name" ] || { echo "add-fragment.sh: not a fragment: $fragment" >&2; exit 2; }

out="$(mktemp "${TMPDIR:-/tmp}/add-fragment.XXXXXX")"
trap 'rm -f "$out"' EXIT
# The last </body> counts: the word can also appear in a code sample or a script.
FRAGMENT="$fragment" NAME="$name" awk '
  BEGIN { start = "<!-- " ENVIRON["NAME"] ": "; end = "<!-- /" ENVIRON["NAME"] " -->" }
  index($0, start) == 1 { inside = 1 }
  inside { if (index($0, end) == 1) inside = 0; next }
  { line[++n] = $0; if (tolower($0) ~ /<\/body>/) at = n }
  END {
    if (inside) { print "add-fragment.sh: the old copy has no end mark" > "/dev/stderr"; exit 1 }
    if (!at) { print "add-fragment.sh: the report has no </body>" > "/dev/stderr"; exit 1 }
    for (i = 1; i <= n; i++) {
      if (i != at) { print line[i]; continue }
      match(tolower(line[i]), /.*<\/body>/)
      cut = RLENGTH - 7
      if (cut > 0) print substr(line[i], 1, cut)
      while ((getline text < ENVIRON["FRAGMENT"]) > 0) print text
      print substr(line[i], cut + 1)
    }
  }' "$report" > "$out"
cat "$out" > "$report"
