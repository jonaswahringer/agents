"""Find this machine's checkout of a repository named by another machine."""
import os
from pathlib import Path

from . import repos
from .repos import Repo


def _is_main_checkout(folder):
    # A linked worktree has a .git file. os.path answers False for folders we may not read.
    return os.path.isdir(os.path.join(folder, ".git"))


def _main_checkouts(folder):
    """A checkout itself, or the checkouts directly inside a folder. Linked worktrees don't count."""
    if os.path.exists(os.path.join(folder, ".git")):
        return [folder] if _is_main_checkout(folder) else []
    if not os.path.isdir(folder):
        return []
    return [str(Path(folder, name).resolve()) for name in os.listdir(folder) if _is_main_checkout(os.path.join(folder, name))]


def _by_identity(folders):
    found = {}
    for path in sorted({checkout for folder in folders for checkout in _main_checkouts(folder)}):
        identity = repos.identity_of(path)
        if identity:
            found.setdefault(identity, []).append(path)
    return found


def known(store):
    """Registered folders, and every checkout they and existing items lead to, by identity."""
    registered = store.checkouts()
    in_use = [path for path in store.repo_paths() if _is_main_checkout(path)]
    return {"registered": registered, "repositories": _by_identity(registered + in_use)}


def register(store, path):
    """Name a checkout, or a folder of checkouts, on this machine."""
    folder = str(Path(path).expanduser().resolve(strict=True))
    if not _main_checkouts(folder):
        raise ValueError(folder + " is not a main Git checkout and has none directly inside")
    store.add_checkout(folder)
    return known(store)


def unregister(store, path):
    store.remove_checkout(str(Path(path).expanduser().resolve()))
    return known(store)


def resolve(store, wanted):
    return Lookup(store).resolve(wanted)


class Lookup:
    """Finds checkouts for several items while asking Git about each repository only once."""

    def __init__(self, store):
        self.store, self._chosen, self._known, self._repos = store, None, None, {}

    def _matches(self, identity):
        if self._chosen is None:
            self._chosen = _by_identity(filter(_is_main_checkout, self.store.checkouts()))
        chosen = self._chosen.get(identity, [])
        if len(chosen) == 1:
            return chosen
        if self._known is None:
            self._known = known(self.store)["repositories"]
        return self._known.get(identity, [])

    def resolve(self, wanted):
        """Turn repos.describe() from another machine into a Repo here, never a guess."""
        path, identity = str(wanted["path"]), wanted.get("identity")
        if not wanted["found"]:
            # Not a folder over there, so it can only mean a folder on this machine.
            if Path(path).is_absolute() and Path(path).is_dir():
                return repos.on_this_machine(path, self.store.state)
            return Repo(note=path + " is not a folder on either machine")
        if not repos.is_identity(identity):
            return Repo(note=path + " has no Git remote, so its checkout on the host is unknown")
        if identity not in self._repos:
            self._repos[identity] = self._checkout_of(identity)
        return self._repos[identity]

    def _checkout_of(self, identity):
        matches = self._matches(identity)
        if len(matches) == 1:
            return repos.on_this_machine(matches[0], self.store.state)._replace(identity=identity)
        if matches:
            return Repo(identity=identity, note=identity + " has several checkouts on the host: " + ", ".join(matches)
                        + "; choose one there with: furnace checkouts add PATH")
        return Repo(identity=identity, note="no checkout of " + identity
                    + " is known on the host; name it there with: furnace checkouts add PATH")
