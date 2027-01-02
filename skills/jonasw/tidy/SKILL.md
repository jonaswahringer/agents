---
name: tidy
description: Trigger this if the user says "tidy" or "tidy up".
---

## Use when

The user wants to free disk space. Nothing is removed until they approve a list.

Run a **mark-and-sweep** over one or more **sweeps**. Each sweep covers one kind of item, such as git worktrees. Mark everything that something still holds; whatever is left is a candidate. Until the user approves a list, the whole run is a **dry run**.

Every row gets a **class**: what the user pays to get the item back.

| Class | Restore cost | Example |
| --- | --- | --- |
| **garbage** | Nothing. Git or the tool recreates it exactly. | A clean worktree whose branch is merged |
| **regenerable** | A reinstall, rebuild, or download. Name the command and a rough time. | `node_modules` (`bun install`) |
| **offloadable** | Downloads again on first use. The copy elsewhere must be verified first. | An iCloud file that is fully uploaded |
| **movable** | Nothing, once it is moved. It needs a place to go. | Model files moved to another disk |
| **review** | Only the user can judge it. | A worktree whose branch has unmerged commits |
| **kept** | Data would be lost, or the item is in use. It is never a candidate. | Uncommitted edits, a running dev server |

## Sweeps

| Sweep | Covers |
| --- | --- |
| [worktrees](sweeps/worktrees.md) | git worktrees across projects or under one folder |

## Sweep contract

A sweep is `sweeps/<name>.md` plus `scripts/<name>/` with three scripts. Adding a sweep needs no change anywhere else.

- `scan.sh [ROOT...]` prints a tab-separated table with a header. Its first columns are always `sweep class mark path size_kb freed_min_kb restore`; sweep-specific columns follow. `mark` says why a row is kept, or which kind of candidate it is. Removal frees between `freed_min_kb` and `size_kb`, because clones and shared stores can free less than `du` counts. `restore` is the command that brings the item back, or `-`. The scan computes classes and marks itself; the sweep file names any mark that only the agent can check.
- `remove.sh PATH...` scans each path again, skips any that is no longer a candidate, and prints `removed PATH SIZE_KB  restore: COMMAND` or `skipped PATH  REASON`. It exits 1 if it skipped anything.
- `test.sh` builds throwaway cases and checks both. `scripts/test.sh` runs every sweep's tests.

Scripts source `scripts/lib.sh` and run on the Bash 3.2 that ships with macOS. They never take settings from the machine in tests.

## Settings

Personal roots live outside this skill, in `~/.config/tidy/config` (or `$XDG_CONFIG_HOME/tidy/config`). One setting per line, a key may repeat, `#` starts a comment, and `~` means the home folder:

```
worktrees.root ~/Projects
worktrees.root ~/work/client
```

A sweep without settings uses its default roots. Folders the user names in the request replace both.

## Steps

1. **Scope.** Use the sweeps and folders the user named. If they named none, run every sweep. Done when the sweeps and roots are stated in one line.
2. **Scan.** Run each sweep's `scan.sh` and save its output to a file in the scratchpad. Done when every sweep has a table.
3. **Mark.** Add the marks that the sweep file says only the agent can check. Done when every row has its final class.
4. **Report.** Run `scripts/summary.sh` on the tables for the totals per sweep and class. List candidates by sweep, largest first, with the freed range and the restore command. Show kept rows grouped by mark so the user can see what was protected, and pass on any hint the sweep file asks for. Use an HTML page past about 15 rows.
5. **Approve.** Ask with the user-input tool, separately for each candidate class: all, pick, or none. Done when you hold an explicit list.
6. **Sweep.** Run each sweep's `remove.sh` with the approved paths. A skip stays skipped; record its reason. Use `rm -rf` only on exact paths the user approved, and only where the sweep file allows it.
7. **Measure.** Report the space freed (`df -k /` before and after), every skipped item with its reason, and the restore command for each item removed.
