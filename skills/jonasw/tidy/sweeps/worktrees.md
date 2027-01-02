# Worktrees sweep

`git worktree remove` keeps the branch, so committed work outlives the checkout. It refuses when tracked changes or untracked files remain, but it deletes git-ignored files such as `.env` without asking, and removing a checkout in use breaks whatever runs there. The marks guard those.

## Scan

Run `bash scripts/worktrees/scan.sh --fetch --gh [ROOT...]` from the skill's folder. Without roots it reads `worktrees.root` from the settings, and without those it searches `~/.t3/worktrees`, `~/.cursor/worktrees` and `~/Projects`, skipping any that do not exist. Pass a folder the user named as the only root. The network calls make a full scan take a few minutes. `--help` explains every column. Each row has a `kind`:

- `main`: a repository's primary checkout. Always `kept`.
- `worktree`: a linked worktree under a root.
- `outside`: a worktree of a scanned repository that lives outside the roots or below the search depth. Say where it lives.
- `orphan`: its `.git` link points to a repository that no longer exists, so its files may be the only copy. Always `kept`. Show its top-level contents, and delete it with `rm -rf` only if the user names that path.
- `gone`: git still lists the worktree, but its directory is missing. Garbage; `git -C <repo> worktree prune` clears it.
- `unknown`: a folder beside worktrees that is not a checkout, such as screenshots or notes. Always `kept`; name it in the report so the user can judge it.

State at the top of the report any repository whose `remote` is `stale` or `skipped`, because its `merged` and `pushed` values may be out of date. Old remote data can hide a merge but never invent one.

## Marks

The scan checks each worktree in this order and records the first mark that holds:

1. **In use**: a process runs inside it, or `git worktree lock` protects it.
2. **Recent**: active less than 3 days ago, or the date is unknown.
3. **Unsaved**: uncommitted changes, untracked files that are not build noise, git-ignored files that are not build noise or copies of the main checkout's, or a detached HEAD with unmerged commits.
4. **Open PR**: with `--gh`, an open pull request for the branch.

An unmarked worktree is **garbage** when its branch is merged, squash-merged, or its PR merged. Otherwise it is **review**, marked `parked: pushed` or `parked: local only`: the branch keeps its unmerged commits after removal, and for *local only* they exist only on this machine. List the two groups separately.

Two marks only the agent can check. Apply them before the report, as `kept` with the mark in parentheses:

- **Thread**: a T3 thread that is not settled is bound to it. When the T3 tools are present, list each project's threads with `t3_thread_list` and `settled: false`, then read each one with `t3_thread_read` to get its `worktreePath`.
- **This session**: the path is the current session's checkout.

## Junk

Finder's `.DS_Store` and similar files hold no work. When a repository tracks them by mistake, Finder changes them, and git would report every worktree as modified. The scan counts such changes in `junk` instead of `dirty`, and removal resets them to the committed version first.

When `junk` is above 0, tell the user which repositories track these files and suggest a commit there that stops it: `git rm --cached` on them, plus a `.gitignore` entry.

## Sweep

- Worktree: `bash scripts/worktrees/remove.sh <path>...`. It scans each path again and skips any that is now kept, deletes only untracked build noise, resets changed tracked junk, and runs `git worktree remove` without `--force`.
- Gone entry: `git -C <repo> worktree prune`.

A T3 thread bound to a removed worktree needs the restore command before it can resume.
