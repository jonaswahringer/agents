# Furnace

A private backlog for ideas and agent work. The Python 3.9+ standard-library
tracker records claims, checkpoints, results and review handoffs. T3 Code handles
scheduling, usage and continuation.

## Commands

The installer links `furnace` into `~/.local/bin/`. `agents update` repairs the
link without selecting the optional Furnace skill or starting work.

```sh
furnace add 'Explore a simpler reconnect flow'
furnace add 'Repair reconnect after sleep' --repo /absolute/project \
  --done-when 'Reconnect works and its regression check passes.' --ready
furnace list
furnace show ITEM_ID
furnace claim ITEM_ID --owner 'exact T3 thread reference'
furnace report
```

Run `python3 tools/furnace/furnace.py` from a checkout if the command is not
installed. See [skill operations](../../skills/jonasw/furnace/operations.md) for
checkpoint fields and recovery.

## State and ownership

State lives in `$XDG_STATE_HOME/agents/furnace` or
`~/.local/state/agents/furnace`, outside Git. Use `--state-dir /private/path`
before a command to select another location. Do not share a live SQLite file
between machines. One machine keeps the backlog; others use it as described below.

Claims are atomic and allow one active item per repository. Each checkpoint
requires its owned run ID. Work waiting for review stays `review`; a successful
agent exit alone is not completion. Existing records and session metadata are
preserved.

## Several machines

One machine, the host, keeps the backlog and decides. It runs a small server, and on
another machine the same commands work on the host's backlog. There is no second copy
to merge. Without a host, Furnace works as before and needs no server.

```text
laptop: furnace claim ...  --https-->  mini: Tailscale Serve  -->  furnace serve  -->  furnace.sqlite3
           |
           +-- host away: new ideas wait in inbox/, list and show use last-copy.json
```

### Set up the host

1. Name the folders that hold your checkouts: `furnace checkouts add ~/code`. One
   checkout works too.
2. Keep `furnace serve --allow you@example.com` running. On a Mac, fill in
   [`launchd.plist.example`](launchd.plist.example), save it as
   `~/Library/LaunchAgents/local.furnace.plist` and run
   `launchctl bootstrap gui/$UID ~/Library/LaunchAgents/local.furnace.plist`.
3. Publish it to your tailnet. The key is made when the server first starts:

   ```sh
   tailscale serve --bg --https=8776 \
     "http://127.0.0.1:3777/$(cat ~/.local/state/agents/furnace/server-key)"
   ```

   Your tailnet policy must allow that port. Never use Tailscale Funnel for it.

After `agents update` on the host, restart the server so it runs the new code:
`launchctl kickstart -k gui/$UID/local.furnace`.

### Set up another machine

1. `furnace host set https://mini.example.ts.net:8776`. It is saved only after the host
   has answered.
2. If the machine has a backlog of its own, `furnace import` shows what would move and
   `furnace import --apply` moves it.

### Who gets in

Tailscale Serve adds the caller's login to each request, and the server accepts only the
logins named with `--allow`. Other machines need no password or token. Tagged devices have
no login and are refused.

The server listens on loopback only. Containers and other programs on the host can reach
that too, so the server ignores every request without its key. Only Tailscale Serve sends
the key. It is in `server-key`, readable only by you, and `tailscale serve status` shows it.
To change it, delete the file, restart the server and publish it again.

`server.log` records who changed something and when, without titles or texts.

### When the host is away

| Command | What happens |
| --- | --- |
| `add` | Saved in a local inbox and sent with the next command that reaches the host. It arrives once, even if an answer got lost. |
| `list`, `show`, `report` | Show the last copy. Its age is on stderr and in each item's `offline_copy`. Unsent ideas have `waiting_to_send`. |
| `claim`, `checkpoint`, `edit`, `import` | Fail and change nothing. They are never saved for later. |

If the connection breaks after a change was sent, the error says that it may have
been saved and how to check. `furnace sync` sends waiting ideas now, and
`furnace sync --discard ID` deletes one.

### Repositories

An item stores the host's path and the repository's Git remote as
`host/owner/name`, without user names, passwords or tokens. A folder on the laptop
is matched to the host's checkout with the same remote. Linked worktrees lead to the
main checkout.

If there is no such checkout, or more than one, the idea is saved without a repo and
`repo_note` says why. Register the right one with `furnace checkouts add PATH` on the
host, then set it with `furnace edit ID --repo PATH`. `furnace checkouts` lists what
the host knows. A path in an item is always the host's path.

### Import

`furnace import --apply` backs up both databases in `backups/` first. Items keep their
id, runs and history. Repeating it adds nothing twice; the host's version wins. Running
work is left out: finish or release it, then import again. Ready work whose repository
is unknown on the host becomes an idea.

### Go back

`furnace host clear` returns to the laptop's own backlog, which was never changed, and
moves unsent ideas into it. Items on the host stay there. On the host, an earlier Furnace
version can still open the database: new data is in tables of its own. After an import,
the backup can replace `furnace.sqlite3` while no Furnace command is running; changes
made since then are lost.

## Code

`furnace.py` starts `tracker/`:

- `store.py`: the SQLite backlog. `local.py` and `remote.py` offer the same methods,
  and `keeper.py` picks one.
- `connection.py`, `protocol.py`, `server.py`: the client's side, the messages, the HTTP
  server. `operations.py` holds what a request may do, without knowing about HTTP.
- `repos.py`, `checkouts.py`: the identity of a repository, and finding its checkout.
- `client_files.py`, `importer.py`, `report.py`, `cli.py`: inbox and last copy, import,
  report, command line.

Raise `VERSION` in `protocol.py` when a message changes in a way the other side would
misread. The client asks for the greeting first, so a mismatch is found before anything
is sent.

## Execution

Use the `furnace` skill to work ready items through T3 Code. The tracker itself
starts no agent or timer, and a server only when you run `furnace serve`. The retired workflow and auto-resume
implementations are on `archive/t3-runtime-tools`.

Old continuation links remain visible in reports. Before releasing one, inspect
its exact session and queue. `clear-resume ITEM_ID --run RUN_ID --reviewed`
reads the legacy queue without launching it and refuses pending or dispatching
jobs. Cancel such jobs explicitly through the archived tooling before clearing.
No new continuation can be armed through Furnace.

## Checks

```sh
python3 -m unittest discover -s tools/furnace -p 'test_*.py' -v
/bin/bash tests/test_furnace_install.sh
```

Tests use temporary homes and a real server behind a fake Tailscale, refuse to run against the real home, and
make no provider or GitHub calls.
