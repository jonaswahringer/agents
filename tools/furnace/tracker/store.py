"""The backlog on this machine: one private SQLite file. Knows nothing about the command line."""
import json
from pathlib import Path
import sqlite3
import uuid

from . import private
from .private import now

DATABASE = "furnace.sqlite3"
STATUSES = ("idea", "ready", "running", "waiting_quota", "review", "done", "blocked", "dropped")
ACTIVE = ("running", "waiting_quota")
EDITABLE = ("title", "repo", "brief", "done_when", "priority", "status")
EDIT_STATUSES = ("idea", "ready", "review", "done", "blocked", "dropped")
SESSION_FIELDS = {"session_id", "session_kind", "resume_expires"}
FIELDS = {"summary", "changes", "checks", "missing", "next_action", "merge", "pr", "branch", "worktree", "report"} | SESSION_FIELDS


SCHEMA = """
    CREATE TABLE IF NOT EXISTS items (
        id TEXT PRIMARY KEY, title TEXT NOT NULL, repo TEXT, brief TEXT NOT NULL,
        done_when TEXT NOT NULL, priority INTEGER NOT NULL, status TEXT NOT NULL,
        created TEXT NOT NULL, updated TEXT NOT NULL, run_id TEXT, result TEXT NOT NULL);
    CREATE TABLE IF NOT EXISTS runs (
        id TEXT PRIMARY KEY, item_id TEXT NOT NULL, owner TEXT NOT NULL,
        started TEXT NOT NULL, updated TEXT NOT NULL, status TEXT NOT NULL,
        resume_job TEXT, resume_state TEXT, result TEXT NOT NULL);
    CREATE TABLE IF NOT EXISTS history (
        sequence INTEGER PRIMARY KEY, item_id TEXT NOT NULL, at TEXT NOT NULL,
        event TEXT NOT NULL, data TEXT NOT NULL);
    CREATE UNIQUE INDEX IF NOT EXISTS active_repo ON items(repo)
        WHERE status IN ('running', 'waiting_quota');
    -- Separate tables, not new columns: released versions insert into items by position.
    CREATE TABLE IF NOT EXISTS item_repos (
        item_id TEXT PRIMARY KEY, identity TEXT, note TEXT);
    CREATE TABLE IF NOT EXISTS checkouts (path TEXT PRIMARY KEY);
"""


def connect(state):
    path = private.private_folder(state) / DATABASE
    db = sqlite3.connect(path, timeout=10)
    db.row_factory = sqlite3.Row
    db.executescript(SCHEMA)
    path.chmod(0o600)
    return db


def back_up(path):
    """Copy a live database with SQLite's own backup, next to it in backups/."""
    name = "furnace-" + now().replace(":", "") + "-" + uuid.uuid4().hex[:4] + ".sqlite3"
    target = private.private_folder(Path(path).parent / "backups") / name
    source, copy = sqlite3.connect(path, timeout=10), sqlite3.connect(target)
    try:
        source.backup(copy)
    finally:
        copy.close()
        source.close()
    target.chmod(0o600)
    return str(target)


class Store:
    """Every read and change of the backlog. Methods return plain JSON-ready values."""

    def __init__(self, state):
        self.state = Path(state)
        self.db = connect(self.state)

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.close()

    def close(self):
        self.db.close()

    def _event(self, item_id, name, data):
        self.db.execute("INSERT INTO history(item_id,at,event,data) VALUES(?,?,?,?)",
                        (item_id, now(), name, json.dumps(data, ensure_ascii=False)))

    def item(self, item_id):
        row = self.db.execute("SELECT * FROM items WHERE id=?", (item_id,)).fetchone()
        if row is None:
            raise ValueError("item not found: " + item_id)
        value = dict(row)
        value["result"] = json.loads(value["result"])
        repo = self.db.execute("SELECT identity,note FROM item_repos WHERE item_id=?", (item_id,)).fetchone()
        value["repo_identity"] = repo["identity"] if repo else None
        if repo and repo["note"]:
            value["repo_note"] = repo["note"]
        return value

    def _set_repo(self, item_id, repo):
        self.db.execute("INSERT OR REPLACE INTO item_repos VALUES(?,?,?)", (item_id, repo.identity, repo.note))

    def items(self):
        return [self.item(row[0]) for row in self.db.execute("SELECT id FROM items ORDER BY priority DESC,created,id")]

    def add(self, title, repo=None, brief="", done_when="", priority=0, ready=False, key=None, created=None):
        """Save an idea. `repo` is a repos.Repo. A `key` that was already used returns that item."""
        if not title.strip():
            raise ValueError("title must not be empty")
        path = repo.path if repo else None
        if ready and (not path or not done_when.strip()):
            raise ValueError("ready work needs a repo and a concrete --done-when")
        key, created = key or uuid.uuid4().hex[:12], created or now()
        with self.db:
            self.db.execute("BEGIN IMMEDIATE")
            earlier = self.db.execute("SELECT created FROM items WHERE id=?", (key,)).fetchone()
            if earlier:
                if earlier["created"] != created:
                    raise ValueError("another item already has the id " + key)
                return self.item(key)
            self.db.execute("INSERT INTO items VALUES(?,?,?,?,?,?,?,?,?,?,?)",
                            (key, title, path, brief, done_when, priority, "ready" if ready else "idea", created, now(), None, "{}"))
            if repo:
                self._set_repo(key, repo)
            self._event(key, "added", {"title": title, **({"repo_note": repo.note} if repo and repo.note else {})})
        return self.item(key)

    def edit(self, key, changes):
        """Change fields of an idle item. A `repo` is a repos.Repo with a path."""
        with self.db:
            self.db.execute("BEGIN IMMEDIATE")
            current = self.item(key)
            if current["status"] in ACTIVE:
                raise ValueError("active work needs an owned checkpoint, not edit")
            changes = {k: v for k, v in changes.items() if v is not None}
            if set(changes) - set(EDITABLE) or changes.get("status", "idea") not in EDIT_STATUSES:
                raise ValueError("edit can't change this")
            if "repo" in changes:
                self._set_repo(key, changes["repo"])
                changes["repo"] = changes["repo"].path
            merged = dict(current, **changes)
            if not merged["title"].strip():
                raise ValueError("title must not be empty")
            if merged["status"] == "ready" and (not merged["repo"] or not merged["done_when"].strip()):
                raise ValueError("ready work needs a repo and a concrete done-when")
            changes["updated"] = now()
            self.db.execute("UPDATE items SET " + ",".join(k + "=?" for k in changes) + " WHERE id=?",
                            [*changes.values(), key])
            self._event(key, "edited", changes)
        return self.item(key)

    def claim(self, owner, key=None, run_id=None):
        """Take ready work. A `run_id` that already owns a claim returns that claim."""
        with self.db:
            self.db.execute("BEGIN IMMEDIATE")
            earlier = self.db.execute("SELECT id FROM items WHERE run_id=?", (run_id,)).fetchone() if run_id else None
            if earlier:
                return self.item(earlier["id"])
            if key:
                current = self.item(key)
                if current["status"] != "ready":
                    raise ValueError("only ready work can be claimed")
            else:
                row = self.db.execute("""SELECT id FROM items WHERE status='ready' AND repo NOT IN
                    (SELECT repo FROM items WHERE status IN ('running','waiting_quota'))
                    ORDER BY priority DESC,created,id LIMIT 1""").fetchone()
                if row is None:
                    return {"status": "idle", "reason": "no unclaimed ready work"}
                current = self.item(row[0])
            run_id = run_id or str(uuid.uuid4())
            # A session belongs to the run that saved it; a new run must save its own
            # before anything can resume it. The rest of the handoff carries over.
            result = {k: v for k, v in current["result"].items() if k not in SESSION_FIELDS}
            self.db.execute("UPDATE items SET status='running',run_id=?,result=?,updated=? WHERE id=?",
                            (run_id, json.dumps(result), now(), current["id"]))
            self.db.execute("INSERT INTO runs VALUES(?,?,?,?,?,?,?,?,?)", (run_id, current["id"], owner, now(), now(), "running", None, None, "{}"))
            self._event(current["id"], "claimed", {"run_id": run_id, "owner": owner})
        return self.item(current["id"])

    def checkpoint(self, key, run_id, status, result):
        if status not in ("running", "waiting_quota", "review", "done", "blocked", "ready", "dropped"):
            raise ValueError("invalid checkpoint status")
        if not isinstance(result, dict) or set(result) - FIELDS:
            raise ValueError("checkpoint must be an object containing only " + ", ".join(sorted(FIELDS)))
        if any(not isinstance(v, str) for v in result.values()):
            raise ValueError("checkpoint fields must be strings")
        if status != "running" and not result.get("summary", "").strip():
            raise ValueError("a checkpoint needs an honest summary")
        with self.db:
            self.db.execute("BEGIN IMMEDIATE")
            current = self.item(key)
            if current["run_id"] != run_id or current["status"] not in ("running", "waiting_quota"):
                raise ValueError("run does not own active work")
            run = self.db.execute("SELECT * FROM runs WHERE id=?", (run_id,)).fetchone()
            if status != "waiting_quota" and run["resume_job"]:
                if run["resume_job"] == "arming" or resume_status(run) in ("pending", "dispatching"):
                    raise ValueError("inspect and cancel/clear the pending continuation before changing this item")
            merged = dict(current["result"], **result)
            self.db.execute("UPDATE items SET status=?,result=?,updated=? WHERE id=?", (status, json.dumps(merged), now(), key))
            self.db.execute("UPDATE runs SET status=?,result=?,updated=? WHERE id=?", (status, json.dumps(merged), now(), run_id))
            self._event(key, "checkpoint", {"run_id": run_id, "status": status, **result})
        return self.item(key)

    def clear_resume(self, key, run_id, reviewed):
        if not reviewed:
            raise ValueError("--reviewed is required after inspecting the exact session and continuation queue")
        current = self.item(key)
        run = self.db.execute("SELECT * FROM runs WHERE id=?", (run_id,)).fetchone()
        if current["run_id"] != run_id or run is None or not run["resume_job"]:
            raise ValueError("no continuation belongs to this run")
        if run["resume_job"] != "arming":
            if resume_status(run) in ("pending", "dispatching"):
                raise ValueError("cancel or finish the active continuation before clearing its link")
        with self.db:
            self._event(key, "resume_cleared", {"run_id": run_id, "previous_job": run["resume_job"], "reviewed": True})
            self.db.execute("UPDATE runs SET resume_job=NULL,resume_state=NULL WHERE id=?", (run_id,))
        return self.item(key)

    def show(self, key):
        result = self.item(key)
        for table, order in (("runs", "started"), ("history", "sequence")):
            rows = self.db.execute("SELECT * FROM " + table + " WHERE item_id=? ORDER BY " + order, (key,))
            result[table] = [dict(row) for row in rows]
        return result

    def snapshot(self):
        """Every item with its runs and history, in list order."""
        with self.db:
            self.db.execute("BEGIN")
            return [self.show(current["id"]) for current in self.items()]

    def insert(self, items):
        """Add items from another machine with their runs and history, all or none."""
        with self.db:
            self.db.execute("BEGIN IMMEDIATE")
            for item, repo in items:
                self.db.execute("INSERT INTO items VALUES(?,?,?,?,?,?,?,?,?,?,?)",
                                (item["id"], item["title"], repo.path, item["brief"], item["done_when"], item["priority"],
                                 item["status"], item["created"], item["updated"], item["run_id"], json.dumps(item["result"])))
                self._set_repo(item["id"], repo)
                for run in item["runs"]:
                    self.db.execute("INSERT INTO runs VALUES(?,?,?,?,?,?,?,?,?)",
                                    [run[name] for name in ("id", "item_id", "owner", "started", "updated", "status",
                                                            "resume_job", "resume_state", "result")])
                for old in item["history"]:
                    self.db.execute("INSERT INTO history(item_id,at,event,data) VALUES(?,?,?,?)",
                                    (item["id"], old["at"], old["event"], old["data"]))
                came_from = item["repo"]["path"] if item["repo"] else None
                self._event(item["id"], "imported", {"repo_there": came_from, "repo_note": repo.note})

    def repo_paths(self):
        return [row[0] for row in self.db.execute("SELECT DISTINCT repo FROM items WHERE repo IS NOT NULL ORDER BY repo")]

    def checkouts(self):
        return [row[0] for row in self.db.execute("SELECT path FROM checkouts ORDER BY path")]

    def add_checkout(self, path):
        with self.db:
            self.db.execute("INSERT OR IGNORE INTO checkouts VALUES(?)", (path,))

    def remove_checkout(self, path):
        with self.db:
            if not self.db.execute("DELETE FROM checkouts WHERE path=?", (path,)).rowcount:
                raise ValueError("not registered: " + path)


def resume_status(run):
    queue = Path(run["resume_state"]).expanduser().resolve() / "jobs.sqlite3"
    with sqlite3.connect(queue.as_uri() + "?mode=ro", uri=True) as legacy:
        row = legacy.execute("SELECT status FROM jobs WHERE id=?", (run["resume_job"],)).fetchone()
    if row is None:
        raise ValueError("cannot confirm the legacy continuation; inspect its archived queue")
    return row[0]
