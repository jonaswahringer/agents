#!/usr/bin/env python3
"""One folder per checkout for large files that are not part of the project.

An agent asks for it with `scratch dir`. Once the checkout is gone, `scratch
sweep --apply` removes the folder, and packs its small text files first.
"""

import argparse
import contextlib
import datetime as dt
import fcntl
import hashlib
import json
import os
import shlex
import shutil
import subprocess
import sys
import time
from pathlib import Path

import contents
from contents import Kept

HOME = Path.home()
DAY = 24 * 60 * 60
# T3 Code and git can make a removed checkout again, so its folder waits a day.
GRACE = DAY
# A checkout on a drive that is not there now is not gone.
MOUNTS = {"/", "/Volumes", "/mnt", "/media", "/run/media"}
REMOVING = ".removing-"


def xdg(name, default):
    return Path(os.environ.get(name) or HOME / default) / "agents" / "scratch"


class Store:
    """The folders are in the cache, and what is known of them is in the state."""

    def __init__(self):
        self.folders = xdg("XDG_CACHE_HOME", ".cache")
        self.state = xdg("XDG_STATE_HOME", ".local/state")
        self.records = self.state / "owners"
        self.saved = self.state / "saved"

    @contextlib.contextmanager
    def locked(self):
        for folder in (self.folders, self.records):
            folder.mkdir(parents=True, exist_ok=True, mode=0o700)
        with open(self.state / "lock", "w") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            yield

    def names(self):
        with contextlib.suppress(FileNotFoundError):
            return sorted(entry.name for entry in self.folders.iterdir()
                          if entry.is_dir() and not entry.is_symlink()
                          and not entry.name.startswith(REMOVING))
        return []

    def read(self, name):
        try:
            return json.loads((self.records / (name + ".json")).read_text())
        except (OSError, ValueError):
            return None

    def write(self, name, record):
        path = self.records / (name + ".json")
        half = path.with_suffix(".new")
        half.write_text(json.dumps(record, indent=2) + "\n")
        os.replace(half, path)

    def forget(self, name):
        with contextlib.suppress(FileNotFoundError):
            (self.records / (name + ".json")).unlink()


# --- Owners -------------------------------------------------------------------

def ask_git(folder, *args):
    result = subprocess.run(["git", "-C", str(folder), *args],
                            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
    return result.stdout.strip() if result.returncode == 0 else None


def owner_of(folder):
    top = ask_git(folder, "rev-parse", "--show-toplevel")
    if top is None:
        raise SystemExit("scratch: %s is not in a git checkout. Name the folder it is for: "
                         "scratch dir --for FOLDER" % folder)
    return Path(top).resolve()


def folder_name(owner):
    return "%s-%s" % (owner.name, hashlib.sha256(os.fsencode(owner)).hexdigest()[:8])


def is_gone(owner):
    if os.path.lexists(owner):
        return False
    parent = Path(owner).parent
    while not parent.exists():
        parent = parent.parent
    if str(parent) in MOUNTS:
        raise Kept("its checkout is on a drive that is not there")
    return True


# --- Commands -----------------------------------------------------------------

def command_dir(store, options):
    if options.owner:
        owner = Path(options.owner).resolve()
        if not owner.is_dir():
            raise SystemExit("scratch: %s is not a folder" % owner)
    else:
        owner = owner_of(Path.cwd())
    name = folder_name(owner)
    with store.locked():
        (store.folders / name).mkdir(exist_ok=True, mode=0o700)
        repository = ask_git(owner, "rev-parse", "--path-format=absolute", "--git-common-dir")
        store.write(name, {"owner": str(owner), "repository": repository})
    print(store.folders / name)


def command_list(store, options):
    for name in store.names():
        record = store.read(name)
        owner = record["owner"] if record else "unknown"
        print("%8s  %s  for %s%s" % (
            readable(contents.size(store.folders / name)), store.folders / name, owner,
            "" if record is None or os.path.lexists(owner) else " (gone)"))


def command_sweep(store, options):
    with store.locked():
        for left in store.folders.glob(REMOVING + "*"):
            if options.apply:
                contents.remove(left)
        now = time.time()
        for name in store.names():
            try:
                result = sweep_one(store, name, now, options.apply)
            except (Kept, OSError) as reason:
                result = "kept: %s" % reason
            if result:
                print("%s  %s" % (store.folders / name, result))
        if options.warn_below is not None:
            warn(store, options)


def sweep_one(store, name, now, apply):
    """What happened to one folder, or None when its checkout is still there."""
    folder, record = store.folders / name, store.read(name)
    if record is None:
        raise Kept("nobody knows whose it is")
    if not is_gone(record["owner"]):
        if record.pop("gone_since", None) and apply:
            store.write(name, record)
        return None
    since = record.setdefault("gone_since", now)
    if apply:
        store.write(name, record)
    if now - since < GRACE:
        raise Kept("its checkout was there less than a day ago")

    # The paths come from the system, which knows only the real ones.
    real = os.path.realpath(folder)
    if any(contents.within(path, real) for path in contents.open_paths()):
        raise Kept("in use")
    link = contents.link_into(folder, places_with_links(store, name, record))
    if link:
        raise Kept("%s links to it" % link)
    contents.check_repositories(folder)
    freed = "up to %s" % readable(contents.size(folder))
    if not apply:
        return "would be removed, frees %s" % freed

    day = dt.datetime.fromtimestamp(now).strftime("%Y-%m-%d-%H%M%S")
    archive = store.saved / ("%s-%s.tar.gz" % (name, day))
    saved = contents.save_text(folder, archive)
    # Renamed first, so a folder that is only half removed is never used again.
    removing = store.folders / (REMOVING + name)
    os.rename(folder, removing)
    store.forget(name)
    contents.remove(removing)
    return "removed, frees %s%s" % (
        freed, "; %d text files are in %s" % (saved, archive) if saved else "")


def places_with_links(store, name, record):
    """The other scratch folders, and every checkout that could use this one."""
    places = {str(store.folders / other) for other in store.names() if other != name}
    for other in store.names():
        places.add((store.read(other) or {}).get("owner"))
    repository = record.get("repository")
    listed = ask_git(repository, "worktree", "list", "--porcelain") if repository else None
    for line in (listed or "").splitlines():
        if line.startswith("worktree "):
            places.add(line[len("worktree "):])
    return sorted(place for place in places if place and os.path.isdir(place))


def warn(store, options):
    """Tells the user once when the disk gets full, and again after it had room."""
    free, limit = shutil.disk_usage(store.folders).free, options.warn_below * 1024 ** 3
    mark = store.state / "disk-is-low"
    if free >= limit * 1.25 and options.apply:
        mark.unlink(missing_ok=True)
    if free >= limit or mark.exists():
        return
    text = "%s has only %s free" % (os.uname().nodename.split(".")[0], readable(free))
    print(text)
    if options.apply:
        if options.notify:
            subprocess.run([*shlex.split(options.notify), text], check=True, timeout=60)
        mark.touch()


def readable(count):
    for unit in ("B", "KB", "MB"):
        if count < 1024:
            return "%.0f %s" % (count, unit)
        count /= 1024
    return "%.1f GB" % count


def main():
    parser = argparse.ArgumentParser(prog="scratch", description=__doc__.split("\n\n")[0])
    commands = parser.add_subparsers(dest="command", required=True)
    command = commands.add_parser("dir", help="print this checkout's folder, and make it if needed")
    command.add_argument("--for", dest="owner", metavar="FOLDER", help="for another folder, also outside git")
    command.set_defaults(run=command_dir)
    command = commands.add_parser("list", help="show every folder, its size and its checkout")
    command.set_defaults(run=command_list)
    command = commands.add_parser("sweep", help="show the folders whose checkout is gone")
    command.add_argument("--apply", action="store_true", help="save their text files and remove them")
    command.add_argument("--warn-below", type=float, metavar="GB", help="say when less than this is free")
    command.add_argument("--notify", metavar="COMMAND",
                         help="with --apply, run this with the warning as its last argument")
    command.set_defaults(run=command_sweep)
    options = parser.parse_args()
    options.run(Store(), options)


if __name__ == "__main__":
    sys.exit(main())
