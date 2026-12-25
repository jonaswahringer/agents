"""Host side: answer the requests of one connected machine."""
import sqlite3

from . import checkouts, importer, protocol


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


def operations(store):
    return {"snapshot": store.snapshot, "claim": store.claim, "checkpoint": store.checkpoint,
            "clear_resume": store.clear_resume, "add": lambda **fields: _add(store, **fields),
            "edit": lambda **fields: _edit(store, **fields), "import": lambda **fields: importer.receive(store, **fields)}


def serve(store, reader, writer):
    def send(message):
        writer.write(protocol.encode(message))
        writer.flush()

    known = operations(store)
    send(protocol.greeting())
    while True:
        # A request cut off by a lost connection has no line end and is dropped.
        request = protocol.decode(reader.readline(protocol.MAX_LINE))
        if request is None:
            return
        try:
            send({"ok": True, "result": known[request["operation"]](**request["fields"])})
        except (OSError, ValueError, sqlite3.Error) as error:
            if isinstance(error, BrokenPipeError):
                return
            send({"ok": False, "error": str(error)})
        except (AttributeError, KeyError, TypeError) as error:
            send({"ok": False, "error": "the host did not understand the request: " + repr(error)})
