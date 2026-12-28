# Tracker operations

Resolve `<agents-root>` from this skill's real installed path. Below, `furnace`
means the installed command or `python3 "<agents-root>/tools/furnace/furnace.py"`.

```sh
furnace add 'Explore a simpler reconnect flow'
furnace add 'Fix reconnect after sleep' --repo /absolute/project \
  --brief 'Reproduce the saved-session failure.' \
  --done-when 'Reconnect works and its regression check passes.' --ready
furnace list
furnace show ITEM_ID
furnace edit ITEM_ID --status ready --repo /absolute/project --done-when 'Concrete outcome'
furnace claim ITEM_ID --owner 'exact T3 thread or session reference'
furnace report
```

`furnace host` says who keeps the backlog. If it names a host, the same commands work
on that machine's backlog; see [Several machines](#several-machines).

Use `--state-dir /absolute/private/path` before the command to override the
machine-local state directory. Claims are atomic, do not expire, and allow one
active item per repository. A suggestion is not permission to execute it.

## Checkpoints

Write a private JSON file, then run:

```sh
furnace checkpoint ITEM_ID --run RUN_ID --status review --file /private/result.json
```

Result fields are strings; omitted fields retain the previous checkpoint:

```json
{
  "summary": "Reconnect now restores the saved session after sleep.",
  "changes": "Retry after wake uses the saved session ID.",
  "checks": "Regression passed; device test skipped.",
  "missing": "Device test and human review remain.",
  "next_action": "Review the PR and run the device check.",
  "merge": "draft; device behavior is unverified",
  "pr": "https://github.com/owner/repo/pull/123",
  "branch": "furnace/ITEM_ID-reconnect",
  "worktree": "/absolute/worktree",
  "report": "/private/report.md or a reachable report URL"
}
```

Use `running` for progress, `waiting_quota` for a quota stop, `review` for a
handoff, `done` for met done-when, and `blocked` for an unresolved problem.
T3 Code handles scheduling and continuation. Record `session_id`, `session_kind`
and `resume_expires` when known; a new claim drops the previous run's session
fields. A resumed session must use the same owned run and reread current state.

## Several machines

One machine, the host, keeps the backlog. Others reach its Furnace server through
Tailscale with the same commands. Setup, import and going back are changes to the user's machines; run them
only when the user asks.

```sh
furnace checkouts add ~/code   # on the host: where checkouts are looked up
furnace serve --allow LOGIN    # on the host: the server, normally kept running by launchd
furnace host set https://mini.example.ts.net:8776   # on the other machine: use that backlog
furnace import                 # there: what would move from its own backlog
furnace import --apply         # move it, after a backup on both machines
furnace sync                   # send ideas saved offline
furnace host clear             # back to the machine's own backlog
```

`agents update` on the host needs a restart of the server afterwards; ask before doing it.

When the host can't be reached:

- `add` still works. The idea has `waiting_to_send` and is sent once, with the next
  command that reaches the host. Tell the user that it is not on the host yet.
- `list`, `show` and `report` use the last copy; items have `offline_copy` with its age.
  Don't start or repeat work because of a status in it.
- `claim`, `checkpoint`, `edit` and `import` fail and are never saved for later. Don't
  start work without a claim. Keep a checkpoint file and save it when the host is back.
- "May have been saved" or "may have recorded this claim" means the answer got lost.
  Run `furnace show ID` before repeating the command.

Repositories: paths in items are the host's. A local `--repo` is matched by Git remote.
`repo_note` says why none was found; the idea is then saved without a repo and is not
`ready`. Never guess a path. A claim from another machine doesn't bring the checkout
along, so do the work where the item's path exists.

## Legacy continuation recovery

Existing links to the retired continuation queue are preserved. Inspect the exact
session and queue before `clear-resume ITEM_ID --run RUN_ID --reviewed`.
The command reads the old queue without running a service, and refuses pending
or dispatching jobs. The explicit review flag also permits recovery of an
uncertain `arming` marker after inspection. Archived implementations remain
on `archive/t3-runtime-tools`; Furnace no longer arms continuations.
