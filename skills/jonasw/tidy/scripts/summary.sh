#!/usr/bin/env bash
# Totals one or more sweep scans by sweep and class, using only the contract
# columns, so it works for every sweep.
# Runs on the Bash 3.2 that ships with macOS.

set -u

usage() {
  cat <<'EOF'
Usage: summary.sh SCAN.tsv...

Prints one line per sweep and class, largest first, with the number of items
and the space removal would free as a range (freed_min_kb to size_kb). Kept
rows are counted but freed nothing. The last line totals every candidate,
meaning every row that is not kept.
EOF
}

case "${1:-}" in
  ""|-h|--help) usage; [ $# -gt 0 ]; exit $? ;;
esac

awk -F'\t' '
  function human(kb) {
    if (kb >= 1048576) return sprintf("%.1f GB", kb / 1048576)
    if (kb >= 1024) return sprintf("%.0f MB", kb / 1024)
    return sprintf("%d KB", kb)
  }
  FNR == 1 { delete c; for (i = 1; i <= NF; i++) c[$i] = i; next }
  {
    key = $c["sweep"] "\t" $c["class"]
    items[key]++
    if ($c["class"] != "kept") {
      lo[key] += $c["freed_min_kb"]; hi[key] += $c["size_kb"]
      n++; tlo += $c["freed_min_kb"]; thi += $c["size_kb"]
    }
  }
  END {
    for (k in items) {
      split(k, p, "\t")
      range = (p[2] == "kept") ? "-" : human(lo[k]) " to " human(hi[k])
      printf "%d\t%-12s %-12s %6d  %s\n", hi[k], p[1], p[2], items[k], range
    }
    printf "-1\t%-25s %6d  %s to %s\n", "candidates", n, human(tlo), human(thi)
  }
' "$@" | sort -t'	' -k1,1nr | cut -f2-
