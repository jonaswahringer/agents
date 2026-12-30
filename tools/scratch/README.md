# scratch

One folder per checkout for large files that are not part of the project:
downloaded tools, build copies, test data. It is removed after the checkout is gone,
so agents' leftovers no longer fill the disk. Python 3.9+, standard library only.

```sh
cd "$(scratch dir)"     # this checkout's folder, made if needed
scratch list            # every folder, its size and its checkout
scratch sweep           # what would be removed now
scratch sweep --apply   # remove it
```

Outside a Git checkout, name the folder it is for: `scratch dir --for FOLDER`.

## What a sweep does

A folder is removed once its checkout has been gone for a day. The first
`sweep --apply` that finds the checkout gone starts that day. A checkout that comes
back at the same path gets its folder again.

Before that, text files up to 1 MB are packed into
`~/.local/state/agents/scratch/saved/`, because scripts, notes and results can exist
nowhere else. Those archives are kept until you delete them. **Images, models and
other binary files are not saved**, and neither are installed packages.

A folder stays, and the sweep says why, when:

- a process works in it or has a file in it open
- another checkout or scratch folder has a symbolic link into it (it looks five
  folders deep, and not inside `node_modules`)
- it holds a Git checkout with uncommitted changes, or commits that are nowhere else
- it holds a repository whose own Git settings could run a program, such as a filter or
  an include. The sweep runs `git` there, and a download must not decide what that starts
- its text files are larger than 200 MB together
- its checkout is on a drive that is not connected
- nobody knows whose it is

Sizes are "up to", because files that macOS shares between folders free nothing.

## Run it every hour

On a Mac, fill in [`launchd.plist.example`](launchd.plist.example), save it as
`~/Library/LaunchAgents/local.scratch.plist` and run
`launchctl bootstrap gui/$UID ~/Library/LaunchAgents/local.scratch.plist`.
Elsewhere, call `scratch sweep --apply` from cron.

`--warn-below 15` says once when less than 15 GB is free, and again only after there
was room for a while. With `--notify 'COMMAND'`, that command gets the warning as its
last argument.

Folders are in `~/.cache/agents/scratch`, and whose they are is in
`~/.local/state/agents/scratch`. `XDG_CACHE_HOME` and `XDG_STATE_HOME` move them.
Folders that agents made elsewhere are not touched.
