"""What another machine may ask the host to do with its backlog."""
import sqlite3

from . import checkouts, importer


def _add(store, idea):
    repo = checkouts.resolve(store, idea["repo"]) if idea["repo"] else None
    ready = idea["ready"] and not (repo and repo.note)
    return store.add(idea["title"], repo, brief=idea["brief"], done_when=idea["done_when"], priority=idea["priority"],
                     ready=ready, key=idea["id"], created=idea["created"])


def _edit(store, key, changes):
    if "repo" in changes:
        changes["repo"] = checkouts.resolve(store, changes["repo"])
        if changes["repo"].note:
            raise ValueError(changes["repo"].note)
    return store.edit(key, changes)


OPERATIONS = {
    "snapshot": lambda store: store.snapshot(),
    "add": _add,
    "edit": _edit,
    "claim": lambda store, **fields: store.claim(**fields),
    "checkpoint": lambda store, **fields: store.checkpoint(**fields),
    "clear_resume": lambda store, **fields: store.clear_resume(**fields),
    "import": lambda store, **fields: importer.receive(store, **fields),
}


def answer(open_store, request):
    """Carry out one request and return the reply. A refusal is a reply too."""
    try:
        operation, fields = OPERATIONS[request["operation"]], request["fields"]
        with open_store() as store:
            return {"ok": True, "result": operation(store, **fields)}
    except (OSError, ValueError, sqlite3.Error) as error:
        return {"ok": False, "error": str(error)}
    except (AttributeError, KeyError, TypeError) as error:
        return {"ok": False, "error": "the host did not understand the request: " + repr(error)}
