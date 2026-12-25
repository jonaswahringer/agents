"""The backlog on this machine: one private SQLite file. Knows nothing about the command line."""
import datetime as dt
import json
import os
from pathlib import Path
import sqlite3
import uuid

SOURCE_ROOT = Path(__file__).resolve().parents[3]
STATUSES = ("idea", "ready", "running", "waiting_quota", "review", "done", "blocked", "dropped")
SESSION_FIELDS = {"session_id", "session_kind", "resume_expires"}
FIELDS = {"summary", "changes", "checks", "missing", "next_action", "merge", "pr", "branch", "worktree", "report"} | SESSION_FIELDS


def now():
    return dt.datetime.now(dt.timezone.utc).isoformat(timespec="seconds")


def default_state():
    return Path(os.environ.get("XDG_STATE_HOME", str(Path.home() / ".local/state"))) / "agents/furnace"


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
"""


def connect(state):
    state = state.expanduser().resolve()
    if state == SOURCE_ROOT or SOURCE_ROOT in state.parents:
        raise ValueError("private Furnace state must live outside this repository")
    state.mkdir(parents=True, exist_ok=True, mode=0o700)
    state.chmod(0o700)
    db = sqlite3.connect(state / "furnace.sqlite3", timeout=10)
    db.row_factory = sqlite3.Row
    db.executescript(SCHEMA)
    (state / "furnace.sqlite3").chmod(0o600)
    return db


class Store:
    """Every read and change of the backlog. Methods return plain JSON-ready values."""

    def __init__(self, state):
        self.state = Path(state)
        self.db = connect(self.state)

    def __enter__(self):
        return self

    def __exit__(self, *_):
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
        return value

    def items(self):
        return [self.item(row[0]) for row in self.db.execute("SELECT id FROM items ORDER BY priority DESC,created,id")]

    def add(self, title, repo=None, brief="", done_when="", priority=0, ready=False):
        if not title.strip():
            raise ValueError("title must not be empty")
        repo = str(Path(repo).expanduser().resolve(strict=True)) if repo else None
        if repo and not Path(repo).is_dir():
            raise ValueError("repo must be a directory")
        if repo and self.state.resolve().is_relative_to(Path(repo)):
            raise ValueError("private state must live outside the work repository")
        if ready and (not repo or not done_when.strip()):
            raise ValueError("ready work needs a repo and a concrete --done-when")
        key = uuid.uuid4().hex[:12]
        with self.db:
            self.db.execute("INSERT INTO items VALUES(?,?,?,?,?,?,?,?,?,?,?)",
                            (key, title, repo, brief, done_when, priority, "ready" if ready else "idea", now(), now(), None, "{}"))
            self._event(key, "added", {"title": title})
        return self.item(key)

    def edit(self, key, changes):
        with self.db:
            self.db.execute("BEGIN IMMEDIATE")
            current = self.item(key)
            if current["status"] in ("running", "waiting_quota"):
                raise ValueError("active work needs an owned checkpoint, not edit")
            changes = {k: v for k, v in changes.items() if v is not None}
            if "repo" in changes:
                changes["repo"] = str(Path(changes["repo"]).expanduser().resolve(strict=True))
                if not Path(changes["repo"]).is_dir() or self.state.resolve().is_relative_to(Path(changes["repo"])):
                    raise ValueError("repo must be a directory outside private state")
            merged = dict(current, **changes)
            if not merged["title"].strip():
                raise ValueError("title must not be empty")
            if merged["status"] == "ready" and (not merged["repo"] or not merged["done_when"].strip()):
                raise ValueError("ready work needs a repo and a concrete done-when")
            changes["updated"] = now()
            self.db.execute("UPDATE items SET " + ",".join(k + "=?" for k in changes) + " WHERE id=?", list(changes.values()) + [key])
            self._event(key, "edited", changes)
        return self.item(key)

    def claim(self, owner, key=None):
        with self.db:
            self.db.execute("BEGIN IMMEDIATE")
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
            run_id = str(uuid.uuid4())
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
        return [self.show(current["id"]) for current in self.items()]


def resume_status(run):
    queue = Path(run["resume_state"]).expanduser().resolve() / "jobs.sqlite3"
    with sqlite3.connect(queue.as_uri() + "?mode=ro", uri=True) as legacy:
        row = legacy.execute("SELECT status FROM jobs WHERE id=?", (run["resume_job"],)).fetchone()
    if row is None:
        raise ValueError("cannot confirm the legacy continuation; inspect its archived queue")
    return row[0]
