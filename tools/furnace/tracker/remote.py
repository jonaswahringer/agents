"""The backlog when another machine keeps it. The host decides; nothing is merged here."""
import uuid

from . import importer, private, repos
from .ssh import Connection, HostProblem, LostReply, Unreachable


def waiting_item(idea):
    """An unsent idea in the shape of an item."""
    item = {"id": idea["id"], "title": idea["title"], "repo": None, "brief": idea["brief"], "done_when": idea["done_when"],
            "priority": idea["priority"], "status": "ready" if idea["ready"] else "idea", "created": idea["created"],
            "updated": idea["created"], "run_id": None, "result": {}, "repo_identity": None, "waiting_to_send": True}
    if idea["repo"]:
        item.update(repo_identity=idea["repo"]["identity"], repo_note="on this machine: " + idea["repo"]["path"])
    if idea.get("refused"):
        item["refused"] = idea["refused"]
    return dict(item, runs=[], history=[])


class RemoteBacklog:
    def __init__(self, files, say):
        self.files, self.say = files, say
        settings = files.host()
        self.host, self.command = settings["host"], settings["command"]
        self.source = "Recorded on " + self.host + "."

    def __enter__(self):
        return self

    def __exit__(self, *_):
        pass

    # Every contact first sends the ideas that were waiting, and last takes a fresh copy.

    def _send_waiting(self, connection):
        sent = {}
        for idea in self.files.inbox():
            try:
                item = connection.request("add", idea={k: v for k, v in idea.items() if k != "refused"})
            except LostReply:
                raise Unreachable("the connection broke while sending an idea; it stays in the inbox")
            except ValueError as error:
                self.files.keep(dict(idea, refused=str(error)))
                self.say(self.host + " refused idea " + idea["id"] + ", which stays in the inbox: " + str(error))
                continue
            self.files.forget(idea)
            sent[idea["id"]] = item
            if item.get("repo_note"):
                self.say("idea " + item["id"] + " was saved without a repo: " + item["repo_note"])
        return sent

    def _take_copy(self, connection):
        items = connection.request("snapshot")
        try:
            self.files.save_copy(self.host, items)
        except OSError as error:
            self.say("could not save the copy for offline use: " + str(error))
        return items

    def _change(self, operation, **fields):
        with Connection(self.host, self.command) as connection:
            self._send_waiting(connection)
            result = connection.request(operation, **fields)
            try:
                self._take_copy(connection)
            except (LostReply, ValueError):
                self.say("the change was saved, but the copy for offline use is older")
            return result

    def _change_or_explain(self, operation, **fields):
        try:
            return self._change(operation, **fields)
        except Unreachable as error:
            raise ValueError(self._nothing_changed(error))
        except LostReply:
            raise ValueError("no answer from " + self.host + ". The change may have been saved there; check with `furnace show "
                             + str(fields["key"]) + "` before you repeat it")

    def _nothing_changed(self, error):
        return ("nothing was changed, because " + self.host + " can't be reached (" + str(error)
                + "). Only new ideas can be saved offline")

    def _read(self):
        try:
            with Connection(self.host, self.command) as connection:
                self._send_waiting(connection)
                items = self._take_copy(connection)
        except (Unreachable, LostReply) as error:
            copy = self.files.last_copy(self.host)
            reason = str(error) or "no answer"
            if copy is None:
                raise ValueError(self.host + " can't be reached (" + reason + "), and there is no copy of its backlog here yet")
            old = private.age(copy["taken"]) + " old"
            self.say(self.host + " can't be reached (" + reason + "). This is the last copy, " + old + ", from " + copy["taken"])
            self.source = "Last copy from " + self.host + ", " + old + ", taken " + copy["taken"] + "."
            items = [dict(item, offline_copy=old + ", taken " + copy["taken"]) for item in copy["items"]]
        return items + [waiting_item(idea) for idea in self.files.inbox()]

    def snapshot(self):
        return self._read()

    def items(self):
        return [{k: v for k, v in item.items() if k not in ("runs", "history")} for item in self._read()]

    def show(self, key):
        for item in self._read():
            if item["id"] == key:
                return item
        raise ValueError("item not found: " + key)

    def add(self, title, repo=None, brief="", done_when="", priority=0, ready=False):
        if not title.strip():
            raise ValueError("title must not be empty")
        if ready and (not repo or not done_when.strip()):
            raise ValueError("ready work needs a repo and a concrete --done-when")
        for text in (title, brief, done_when, repo or ""):
            text.encode("utf-8")
        # The id is made here, so sending the same idea twice can't create two items.
        idea = {"id": uuid.uuid4().hex[:12], "created": private.now(), "title": title, "brief": brief, "done_when": done_when,
                "priority": priority, "ready": ready, "repo": repos.describe(repo, self.files.state) if repo else None}
        self.files.keep(idea)
        try:
            with Connection(self.host, self.command) as connection:
                sent = self._send_waiting(connection)
                try:
                    self._take_copy(connection)
                except (LostReply, ValueError):
                    pass
        except (Unreachable, HostProblem) as error:
            self.say("idea " + idea["id"] + " is saved on this machine and will be sent with the next command that reaches "
                     + self.host + ": " + str(error))
            sent = {}
        waiting = {left["id"]: left for left in self.files.inbox()}
        if waiting.get(idea["id"], {}).get("refused"):
            raise ValueError("the idea was not added; it stays in the inbox as " + idea["id"])
        # A parallel furnace command may have sent it first; then it is neither here nor in `sent`.
        return sent.get(idea["id"]) or {k: v for k, v in waiting_item(idea).items() if k not in ("runs", "history")}

    def edit(self, key, changes):
        changes = {name: value for name, value in changes.items() if value is not None}
        if "repo" in changes:
            changes["repo"] = repos.describe(changes["repo"], self.files.state)
        return self._change_or_explain("edit", key=key, changes=changes)

    def claim(self, owner, key=None):
        # The run id is made here, so asking again after a lost answer returns the same claim.
        run_id, sent = str(uuid.uuid4()), False
        for _ in range(2):
            try:
                return self._change("claim", owner=owner, key=key, run_id=run_id)
            except LostReply:
                sent = True
            except Unreachable as error:
                if not sent:
                    raise ValueError(self._nothing_changed(error))
                break
        raise ValueError("no answer from " + self.host + ". It may have recorded this claim as run " + run_id
                         + "; look for that run with `furnace list` before you claim again")

    def checkpoint(self, key, run_id, status, result):
        return self._change_or_explain("checkpoint", key=key, run_id=run_id, status=status, result=result)

    def clear_resume(self, key, run_id, reviewed):
        return self._change_or_explain("clear_resume", key=key, run_id=run_id, reviewed=reviewed)

    def sync(self):
        """Send waiting ideas now and take a fresh copy."""
        try:
            with Connection(self.host, self.command) as connection:
                sent = self._send_waiting(connection)
                items = self._take_copy(connection)
        except (Unreachable, LostReply) as error:
            raise ValueError(self.host + " can't be reached (" + (str(error) or "no answer") + "). "
                             + str(len(self.files.inbox())) + " ideas are waiting")
        return {"host": self.host, "sent": sorted(sent), "waiting": [waiting_item(idea) for idea in self.files.inbox()],
                "items": len(items)}

    def discard(self, key):
        for idea in self.files.inbox():
            if idea["id"] == key:
                self.files.forget(idea)
                return {"discarded": idea}
        raise ValueError("no unsent idea " + key)

    def import_own(self, apply):
        """Move this machine's own backlog to the host."""
        items = importer.collect(self.files.state)
        backup = importer.back_up_own(self.files.state) if apply else None
        try:
            result = self._change("import", items=items, apply=apply)
        except Unreachable as error:
            raise ValueError(self._nothing_changed(error))
        except LostReply:
            raise ValueError("no answer from " + self.host + ". Run the import again; items that arrived are not added twice")
        return dict(result, host=self.host, own_backup=backup)
