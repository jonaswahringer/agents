# Shared helpers for tidy sweeps. Source it; do not run it.
# Runs on the Bash 3.2 that ships with macOS: no associative arrays or mapfile.

NL='
'
TAB='	'

# The columns every sweep's scan prints first, in this order.
CONTRACT_COLUMNS="sweep${TAB}class${TAB}mark${TAB}path${TAB}size_kb${TAB}freed_min_kb${TAB}restore"

# Newline-separated sets stand in for associative arrays.
in_set() {
  case "$NL$2" in
    *"$NL$1$NL"*) return 0 ;;
  esac
  return 1
}

field() {
  printf '%s' "${1:--}" | tr '\t\n' '  '
}

# Prints its arguments as one tab-separated row. Empty values become "-".
row() {
  local out="" value
  for value in "$@"; do
    out="$out$(field "$value")$TAB"
  done
  printf '%s\n' "${out%$TAB}"
}

size_kb() {
  du -sk "$1" 2>/dev/null | awk '{ print $1 }'
}

expand_home() {
  case "$1" in
    "~") printf '%s\n' "$HOME" ;;
    "~/"*) printf '%s\n' "$HOME/${1#\~/}" ;;
    *) printf '%s\n' "$1" ;;
  esac
}

# The user's settings file. TIDY_CONFIG overrides it, which the tests use.
config_file() {
  printf '%s\n' "${TIDY_CONFIG:-${XDG_CONFIG_HOME:-$HOME/.config}/tidy/config}"
}

# config_get SWEEP KEY prints every value set as "SWEEP.KEY VALUE", one per line.
# "#" starts a comment, and a leading ~ means the home folder.
config_get() {
  local file value
  file="$(config_file)"
  [ -f "$file" ] || return 0
  awk -v key="$1.$2" '
    { sub(/#.*/, "") }
    $1 == key && NF > 1 { sub(/^[ \t]*[^ \t]+[ \t]+/, ""); sub(/[ \t]+$/, ""); print }
  ' "$file" | while IFS= read -r value; do
    expand_home "$value"
  done
}

# Working directories of running processes, read once per scan.
CWDS=""
load_cwds() {
  CWDS="$(lsof -a -d cwd -Fn 2>/dev/null | sed -n 's/^n//p')"
  if [ -z "$CWDS" ] && [ -d /proc ]; then
    CWDS="$(for p in /proc/[0-9]*; do readlink "$p/cwd" 2>/dev/null; done)"
  fi
}

# How many processes run inside a folder. Call load_cwds first.
procs_in() {
  printf '%s\n' "$CWDS" | awk -v p="$1" '$0 == p || index($0, p "/") == 1' | wc -l | tr -d ' '
}

# Files the operating system writes on its own, such as Finder's .DS_Store.
# They hold no work, even when a repository tracks them by mistake.
is_junk() {
  case "${1##*/}" in
    .DS_Store|._*|Thumbs.db|desktop.ini) return 0 ;;
  esac
  return 1
}

# Output that a build or install recreates, plus operating-system junk.
is_noise() {
  is_junk "$1" && return 0
  case "${1##*/}" in
    __pycache__|node_modules|.venv|venv|dist|build|out|target|coverage|.cache|.next|.nuxt|.svelte-kit|.turbo|.parcel-cache|.vite|.expo|.gradle|DerivedData|.pytest_cache|.mypy_cache|.ruff_cache|*.pyc|*.tsbuildinfo) return 0 ;;
  esac
  return 1
}

# col_of TSV COLUMN PATH prints COLUMN of the row whose path column is PATH.
col_of() {
  printf '%s\n' "$1" | awk -F'\t' -v c="$2" -v p="$3" '
    NR == 1 { for (i = 1; i <= NF; i++) { if ($i == c) n = i; if ($i == "path") pc = i }; next }
    n && $pc == p { print $n; exit }'
}
