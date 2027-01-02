#!/usr/bin/env bash
# Inventory of git checkouts under one or more folders, one tab-separated row each.
# It leaves work trees, indexes, and refs alone. Only --fetch updates
# remote-tracking refs, and the merge check may add unreferenced tree objects,
# which git gc removes.
# Runs on the Bash 3.2 that ships with macOS: no associative arrays or mapfile.

set -u

usage() {
  cat <<'EOF'
Usage: scan.sh [--fetch] [--gh] [--depth N] [--exact] [ROOT...]

Searches each ROOT for git checkouts, then adds every other worktree that the
repositories it found know about. Without ROOT it reads "worktrees.root" lines
from the tidy settings file, and without those it searches ~/.t3/worktrees,
~/.cursor/worktrees and ~/Projects.

  --fetch    fetch origin once per repository first, so "merged" is current
  --gh       look up pull requests for branches with unmerged commits
  --depth N  how deep to search each root (default 4)
  --exact    list only checkouts found under the roots: no outside, gone,
             or unknown rows

Contract columns (shared by every sweep):
  sweep           worktrees
  class           garbage (merged; git recreates it), review (parked: the
                  branch holds unmerged commits), or kept
  mark            why a row is kept, or which kind of garbage or review it is
  path            the checkout
  size_kb         disk usage as du counts it: the most that removal frees
  freed_min_kb    size_kb without build noise: the least that removal frees.
                  Package managers such as bun and pnpm often clone or link
                  build noise from a shared store, so it may free nothing
  restore         the command that brings a removed worktree back

Worktree columns:
  kind            main, worktree, outside (a worktree of a scanned repository
                  that lives outside the roots), orphan (.git link points
                  nowhere), gone (registered, directory missing), or unknown
                  (a folder beside worktrees that is not a checkout)
  repo            the main checkout, the place to run `git worktree` commands
  branch          the checked-out branch, or (detached)
  build_kb        the part of size_kb in build noise
  dirty           tracked changes plus untracked files that are not build noise
  dirty_sample    up to three of those paths
  ignored         git-ignored files that are neither build noise nor exact
                  copies of the same path in the main checkout, such as .env
  ignored_sample  up to three of those paths
  noise           untracked or ignored build noise such as node_modules/
  junk            tracked operating-system files that changed, such as a
                  committed .DS_Store. They hold no work, so they do not count
                  as dirty, and removal resets them first
  ahead           commits on HEAD that the default branch lacks
  merged          yes (HEAD is in the default branch), content (merging would
                  change nothing, as after a squash merge), no, or ? (unknown)
  pushed          yes when a remote branch contains HEAD
  pr              open (any open PR for the branch), merged or closed (a PR
                  containing HEAD), diverged (PRs exist, none contain HEAD),
                  none, or - when not looked up
  remote          fresh (fetched now), stale (fetch failed), skipped (no
                  --fetch), or none (no origin)
  locked          yes when `git worktree lock` protects it
  active_days     days since the last commit, checkout, or reset in this worktree
  procs           processes whose working directory is inside the checkout
EOF
}

. "$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/lib.sh"

# Keep in step with the Recent mark in sweeps/worktrees.md.
RECENT_DAYS=3

FETCH=0
GH=0
DEPTH=4
EXACT=0
ROOTS=""

# Keep `git status` from refreshing the index, so the scan does not count as activity.
export GIT_OPTIONAL_LOCKS=0

while [ $# -gt 0 ]; do
  case "$1" in
    --fetch) FETCH=1 ;;
    --gh) GH=1 ;;
    --depth)
      [ $# -ge 2 ] || { usage >&2; exit 2; }
      DEPTH="$2"
      shift
      ;;
    --exact) EXACT=1 ;;
    -h|--help) usage; exit 0 ;;
    -*) echo "Unknown option: $1" >&2; usage >&2; exit 2 ;;
    *) ROOTS="$ROOTS$1$NL" ;;
  esac
  shift
done

# Roots named on the command line or in the settings must exist; default roots may not.
REQUIRE_ROOTS=1
if [ -z "$ROOTS" ]; then
  ROOTS="$(config_get worktrees root)"
  [ -z "$ROOTS" ] || ROOTS="$ROOTS$NL"
fi
if [ -z "$ROOTS" ]; then
  ROOTS="$HOME/.t3/worktrees$NL$HOME/.cursor/worktrees$NL$HOME/Projects$NL"
  REQUIRE_ROOTS=0
fi

if git merge-tree -h 2>&1 | grep -q -- --write-tree; then
  HAS_MERGE_TREE=1
else
  HAS_MERGE_TREE=0
fi

load_cwds

unquote() {
  local path="${1%\"}"
  path="${path#\"}"
  printf '%s' "${path%/}"
}

# An ignored file that the main checkout holds byte for byte, such as a copied .env.
is_copy_of_main() {
  local copy="$2/$3" original="$1/$3"
  [ -e "$original" ] || return 1
  if [ -d "$copy" ]; then
    diff -rq "$original" "$copy" >/dev/null 2>&1
  else
    cmp -s "$original" "$copy"
  fi
}

default_ref() {
  local ref
  ref="$(git -C "$1" symbolic-ref -q refs/remotes/origin/HEAD 2>/dev/null)"
  for ref in $ref refs/remotes/origin/main refs/remotes/origin/master refs/heads/main refs/heads/master; do
    if git -C "$1" show-ref --verify -q "$ref"; then
      printf '%s\n' "$ref"
      return 0
    fi
  done
  return 1
}

# plural COUNT SINGULAR [PLURAL]
plural() {
  if [ "$1" = 1 ]; then printf '%s %s' "$1" "$2"; else printf '%s %s' "$1" "${3:-$2s}"; fi
}

# ── One row ──────────────────────────────────────────────────────────────────
# scan_checkout and the simple rows fill these, then emit classifies and prints.

clear_row() {
  kind="" dir="" repo="" branch="" size="" build_kb=0 dirty=0 dirty_sample="" ignored=0
  ignored_sample="" noise=0 junk=0 ahead="" merged="" pushed="" pr="" remote="" locked=""
  active="" procs="" head=""
}

# Sets CLASS and MARK from the row, checking the marks in the order sweeps/worktrees.md lists them.
classify() {
  CLASS=kept
  case "$kind" in
    main) MARK="main checkout"; return ;;
    orphan) MARK="orphan: its repository is missing, so these files may be the only copy"; return ;;
    unknown) MARK="unknown: not a checkout"; return ;;
    gone) CLASS=garbage MARK="gone: directory missing"; return ;;
  esac

  if [ "$procs" != 0 ]; then MARK="in use: $(plural "$procs" process processes)"; return; fi
  if [ "$locked" = yes ]; then MARK="in use: locked"; return; fi
  case "$active" in
    ''|*[!0-9]*) MARK="recent: activity date unknown"; return ;;
  esac
  if [ "$active" -lt "$RECENT_DAYS" ]; then MARK="recent: active $active days ago"; return; fi
  if [ "$dirty" != 0 ]; then MARK="unsaved: $(plural "$dirty" "uncommitted change") ($dirty_sample)"; return; fi
  if [ "$ignored" != 0 ]; then MARK="unsaved: $(plural "$ignored" "git-ignored file") ($ignored_sample)"; return; fi
  if [ "$branch" = "(detached)" ] && [ "$merged" != yes ] && [ "$merged" != content ]; then
    MARK="unsaved: detached HEAD with unmerged commits"
    return
  fi
  if [ "$pr" = open ]; then MARK="open PR"; return; fi

  case "$merged" in
    yes) CLASS=garbage MARK="merged"; return ;;
    content) CLASS=garbage MARK="squash-merged"; return ;;
  esac
  if [ "$pr" = merged ]; then CLASS=garbage MARK="PR merged"; return; fi
  CLASS=review
  if [ "$pushed" = yes ]; then MARK="parked: pushed"; else MARK="parked: local only"; fi
}

restore_command() {
  case "$kind" in
    worktree|outside) ;;
    *) printf -- '-'; return ;;
  esac
  if [ "$branch" = "(detached)" ]; then
    printf 'git -C %q worktree add --detach %q %s' "$repo" "$dir" "$head"
  else
    printf 'git -C %q worktree add %q %q' "$repo" "$dir" "$branch"
  fi
}

emit() {
  local freed_min=0 restore=-
  classify
  if [ -n "$size" ]; then
    freed_min=$((size - build_kb))
    [ "$freed_min" -ge 0 ] || freed_min=0
  fi
  [ "$CLASS" = kept ] || restore="$(restore_command)"
  row worktrees "$CLASS" "$MARK" "$dir" "$size" "$freed_min" "$restore" \
    "$kind" "$repo" "$branch" "$build_kb" "$dirty" "$dirty_sample" "$ignored" "$ignored_sample" \
    "$noise" "$junk" "$ahead" "$merged" "$pushed" "$pr" "$remote" "$locked" "$active" "$procs"
}

# A row for something that is not a usable checkout: orphan, gone, or unknown.
simple_row() {
  clear_row
  kind="$1" dir="$2" repo="${3:-}" size="${4:-}"
  emit
}

# ── Repositories ─────────────────────────────────────────────────────────────

SEEN_CHECKOUTS=""
SEEN_REPOS=""
REPO_REMOTES=""
OUTSIDE=""
LOCKED=""
WORKTREE_PARENTS=""
GONE_ROWS=""

repo_remote() {
  printf '%s' "$REPO_REMOTES" | awk -F'\t' -v r="$1" '$1 == r { print $2; exit }'
}

# Fetch once per repository, and note the worktrees git lists for it.
visit_repo() {
  local repo="$1" line path="" first=1 remote
  in_set "$repo" "$SEEN_REPOS" && return 0
  SEEN_REPOS="$SEEN_REPOS$repo$NL"

  if ! git -C "$repo" remote get-url origin >/dev/null 2>&1; then
    remote=none
  elif [ "$FETCH" -eq 0 ]; then
    remote=skipped
  elif git -C "$repo" fetch --quiet origin </dev/null >/dev/null 2>&1; then
    remote=fresh
  else
    remote=stale
  fi
  REPO_REMOTES="$REPO_REMOTES$repo$TAB$remote$NL"

  while IFS= read -r line; do
    case "$line" in
      "worktree "*)
        path="${line#worktree }"
        # The first entry is the main checkout, which is never listed from outside.
        if [ "$first" -eq 0 ]; then OUTSIDE="$OUTSIDE$path$NL"; fi
        first=0
        ;;
      locked*) LOCKED="$LOCKED$path$NL" ;;
      prunable*) GONE_ROWS="$GONE_ROWS$(simple_row gone "$path" "$repo")$NL" ;;
    esac
  done <<EOF
$(git -C "$repo" worktree list --porcelain 2>/dev/null)
EOF
}

# The newest of the last commit and the last HEAD move recorded for this worktree.
active_days() {
  local commit moved newest
  commit="$(git -C "$1" log -1 --format=%ct 2>/dev/null)"
  moved="$(git -C "$1" reflog -1 --date=unix --format=%gd HEAD 2>/dev/null | sed -n 's/.*@{\([0-9]*\)}.*/\1/p')"
  newest="${commit:-0}"
  if [ -n "$moved" ] && [ "$moved" -gt "$newest" ]; then newest="$moved"; fi
  if [ "$newest" -eq 0 ]; then
    echo "?"
  else
    echo $(( ($(date +%s) - newest) / 86400 ))
  fi
}

# The state of the most relevant pull request for a branch.
pr_state() {
  local dir="$1" branch="$2" head="$3" state oid open=0 merged=0 closed=0 any=0
  while read -r state oid; do
    [ -n "$state" ] || continue
    any=1
    case "$state" in
      OPEN) open=1 ;;
      *)
        if [ "$oid" = "$head" ] || git -C "$dir" merge-base --is-ancestor "$head" "$oid" 2>/dev/null; then
          if [ "$state" = MERGED ]; then merged=1; else closed=1; fi
        fi
        ;;
    esac
  done <<EOF
$(cd "$dir" && gh pr list --head "$branch" --state all --limit 20 --json state,headRefOid --jq '.[] | "\(.state) \(.headRefOid)"' </dev/null 2>/dev/null)
EOF
  if [ "$open" -eq 1 ]; then echo open
  elif [ "$merged" -eq 1 ]; then echo merged
  elif [ "$closed" -eq 1 ]; then echo closed
  elif [ "$any" -eq 1 ]; then echo diverged
  else echo none
  fi
}

# Sorts each `git status` entry into dirty, ignored, noise, or junk.
count_status() {
  local line entry
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    entry="$(unquote "${line:3}")"
    case "$line" in
      "!! "*)
        if is_noise "$entry"; then
          noise=$((noise + 1))
          build_kb=$((build_kb + $(size_kb "$dir/$entry")))
        elif [ "$kind" != main ] && [ -d "$repo/.git" ] && is_copy_of_main "$repo" "$dir" "$entry"; then
          :
        else
          ignored=$((ignored + 1))
          if [ "$ignored" -le 3 ]; then ignored_sample="${ignored_sample:+$ignored_sample, }$entry"; fi
        fi
        continue
        ;;
      "?? "*)
        if is_noise "$entry"; then
          noise=$((noise + 1))
          build_kb=$((build_kb + $(size_kb "$dir/$entry")))
          continue
        fi
        ;;
      *)
        # A changed tracked file. Renames ("old -> new") always count as work.
        case "$entry" in
          *" -> "*) ;;
          *) if is_junk "$entry"; then junk=$((junk + 1)); continue; fi ;;
        esac
        ;;
    esac
    dirty=$((dirty + 1))
    if [ "$dirty" -le 3 ]; then dirty_sample="${dirty_sample:+$dirty_sample, }$entry"; fi
  done <<EOF
$(git -C "$dir" status --porcelain --ignored 2>/dev/null)
EOF
}

scan_checkout() {
  local gitdir common def
  clear_row
  dir="$1" kind="$2"

  if [ -d "$dir/.git" ]; then
    kind=main
  elif [ -f "$dir/.git" ]; then
    gitdir="$(sed -n 's/^gitdir: //p' "$dir/.git" | head -n 1)"
    case "$gitdir" in
      /*) ;;
      *) gitdir="$dir/$gitdir" ;;
    esac
    if [ ! -d "$gitdir" ]; then
      simple_row orphan "$dir" "" "$(size_kb "$dir")"
      return 0
    fi
    case "$gitdir" in
      */modules/*) return 0 ;;  # a submodule belongs to its parent checkout
    esac
    if [ "$kind" = worktree ]; then WORKTREE_PARENTS="$WORKTREE_PARENTS${dir%/*}$NL"; fi
  else
    return 0
  fi

  common="$(git -C "$dir" rev-parse --path-format=absolute --git-common-dir 2>/dev/null)" || return 0
  case "$common" in
    */.git) repo="${common%/.git}" ;;
    *) repo="$common" ;;
  esac
  visit_repo "$repo"

  branch="$(git -C "$dir" symbolic-ref --short -q HEAD)" || branch="(detached)"
  head="$(git -C "$dir" rev-parse -q --verify HEAD 2>/dev/null)"

  count_status

  ahead="?"
  merged="?"
  if [ -n "$head" ] && def="$(default_ref "$dir")"; then
    ahead="$(git -C "$dir" rev-list --count "$def..HEAD" 2>/dev/null || echo "?")"
    if [ "$ahead" = 0 ]; then
      merged=yes
    elif [ "$ahead" != "?" ] && [ "$HAS_MERGE_TREE" -eq 1 ]; then
      # Merging into the default branch would change nothing: the work is already there.
      if [ "$(git -C "$dir" merge-tree --write-tree "$def" HEAD 2>/dev/null | head -n 1)" = \
           "$(git -C "$dir" rev-parse "$def^{tree}" 2>/dev/null)" ]; then
        merged=content
      else
        merged=no
      fi
    fi
  fi

  pushed=no
  if [ -n "$head" ] && [ -n "$(git -C "$dir" for-each-ref --contains HEAD --count=1 --format=x refs/remotes 2>/dev/null)" ]; then
    pushed=yes
  fi

  locked=no
  if in_set "$dir" "$LOCKED"; then locked=yes; fi

  pr="-"
  if [ "$GH" -eq 1 ] && [ "$merged" != yes ] && [ "$merged" != content ] && [ "$branch" != "(detached)" ]; then
    pr="$(pr_state "$dir" "$branch" "$head")"
  fi

  size="$(size_kb "$dir")"
  remote="$(repo_remote "$repo")"
  active="$(active_days "$dir")"
  procs="$(procs_in "$dir")"
  emit
}

# ── Walk the roots ───────────────────────────────────────────────────────────

printf '%s\tkind\trepo\tbranch\tbuild_kb\tdirty\tdirty_sample\tignored\tignored_sample\tnoise\tjunk\tahead\tmerged\tpushed\tpr\tremote\tlocked\tactive_days\tprocs\n' "$CONTRACT_COLUMNS"

while IFS= read -r root; do
  [ -n "$root" ] || continue
  if [ ! -d "$root" ]; then
    [ "$REQUIRE_ROOTS" -eq 0 ] || echo "warning: not a directory: $root" >&2
    continue
  fi
  root="$(cd "$root" && pwd -P)"
  while IFS= read -r gitpath; do
    [ -n "$gitpath" ] || continue
    path="${gitpath%/.git}"
    in_set "$path" "$SEEN_CHECKOUTS" && continue
    SEEN_CHECKOUTS="$SEEN_CHECKOUTS$path$NL"
    scan_checkout "$path" worktree
  done <<EOF
$(find "$root" -maxdepth "$DEPTH" \( -name node_modules -o -name .venv -o -name target -o -name .Trash \) -prune \
  -o -name .git -print -prune 2>/dev/null | sort)
EOF
done <<EOF
$ROOTS
EOF

[ "$EXACT" -eq 0 ] || exit 0

# Worktrees of the scanned repositories that live outside the roots.
while IFS= read -r path; do
  [ -n "$path" ] && [ -d "$path" ] || continue
  path="$(cd "$path" && pwd -P)"
  in_set "$path" "$SEEN_CHECKOUTS" && continue
  SEEN_CHECKOUTS="$SEEN_CHECKOUTS$path$NL"
  scan_checkout "$path" outside
done <<EOF
$(printf '%s' "$OUTSIDE" | sort -u)
EOF

printf '%s' "$GONE_ROWS" | sort -u

# Folders beside worktrees that hold no checkout, such as screenshots or notes.
printf '%s' "$WORKTREE_PARENTS" | sort -u | while IFS= read -r parent; do
  [ -n "$parent" ] || continue
  for child in "$parent"/*; do
    [ -d "$child" ] || continue
    case "$NL$SEEN_CHECKOUTS" in
      *"$NL$child$NL"*|*"$NL$child/"*) continue ;;
    esac
    simple_row unknown "$child" "" "$(size_kb "$child")"
  done
done
