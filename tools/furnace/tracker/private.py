"""The private folder every backlog lives in, and safe writes to it."""
import datetime as dt
import json
import os
from pathlib import Path
import tempfile

SOURCE_ROOT = Path(__file__).resolve().parents[3]


def now():
    return dt.datetime.now(dt.timezone.utc).isoformat(timespec="seconds")


def age(since):
    minutes = int((dt.datetime.now(dt.timezone.utc) - dt.datetime.fromisoformat(since)).total_seconds() // 60)
    for size, unit in ((24 * 60, "day"), (60, "hour")):
        if minutes >= size:
            count = minutes // size
            return str(count) + " " + unit + ("s" if count > 1 else "")
    return "less than a minute" if minutes < 1 else str(minutes) + " min"


def default_state():
    return Path(os.environ.get("XDG_STATE_HOME", str(Path.home() / ".local/state"))) / "agents/furnace"


def private_folder(path):
    path = Path(path).expanduser().resolve()
    if path == SOURCE_ROOT or SOURCE_ROOT in path.parents:
        raise ValueError("private Furnace state must live outside this repository")
    path.mkdir(parents=True, exist_ok=True, mode=0o700)
    path.chmod(0o700)
    return path


def write_json(path, value):
    write_text(path, json.dumps(value))


def write_text(path, text):
    """Replace a file in one step, so a crash never leaves half of it."""
    handle, temporary = tempfile.mkstemp(dir=private_folder(path.parent), prefix=".new-")
    try:
        with os.fdopen(handle, "w", encoding="ascii") as file:
            file.write(text)
            file.flush()
            os.fsync(file.fileno())
        os.replace(temporary, path)
    except BaseException:
        os.unlink(temporary)
        raise


def read_json(path):
    try:
        return json.loads(path.read_text(encoding="ascii"))
    except FileNotFoundError:
        return None
