"""Move a machine's own backlog into the host's, once and repeatably."""
from pathlib import Path
import sqlite3

from . import checkouts, private, repos
from .store import ACTIVE, DATABASE, Store, back_up


def has_own(state):
    path = Path(state) / DATABASE
    if not path.exists():
        return 0
    with Store(state) as store:
        return len(store.items())


def collect(state):
    """This machine's items, each with what the host needs to find its repository."""
    if not (Path(state) / DATABASE).exists():
        return []
    with Store(state) as store:
        items = store.snapshot()
    for item in items:
        wanted = None
        if item["repo"]:
            identity = repos.identity_of(item["repo"]) if Path(item["repo"]).is_dir() else None
            # found: this path belongs to the other machine, even if the folder is gone.
            wanted = {"path": item["repo"], "found": True, "identity": identity or item["repo_identity"]}
        item["repo"] = wanted
    return items


def back_up_own(state):
    path = Path(state) / DATABASE
    return back_up(path) if path.exists() else None


def receive(store, items, apply):
    """Host side. Without `apply`, report what would happen and change nothing."""
    existing = {item["id"]: item for item in store.items()}
    titles = {}
    for item in existing.values():
        titles.setdefault(item["title"].strip().casefold(), []).append(item["id"])
    report = {"applied": False, "new": [], "already_there": [], "skipped": [], "backup": None}
    accepted = []
    for item in items:
        line = {"id": item["id"], "title": item["title"], "status": item["status"]}
        there = existing.get(item["id"])
        if there and there["created"] == item["created"]:
            report["already_there"].append(line)
        elif there:
            report["skipped"].append(dict(line, reason="the host has another item with this id"))
        elif item["status"] in ACTIVE:
            report["skipped"].append(dict(line, reason="work is running; finish or release it on its machine, then import again"))
        else:
            repo = checkouts.resolve(store, item["repo"]) if item["repo"] else repos.Repo()
            if repo.note:
                line["repo_note"] = repo.note
                if item["status"] == "ready":
                    line["status"] = "idea"
            same = titles.get(item["title"].strip().casefold())
            if same:
                line["same_title_as"] = same
            report["new"].append(line)
            accepted.append((dict(item, status=line["status"]), repo))
    if apply and accepted:
        report["backup"] = back_up(store.state / DATABASE)
        store.insert(accepted)
    report["applied"] = bool(apply)
    return report
