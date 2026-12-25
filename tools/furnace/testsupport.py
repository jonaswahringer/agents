"""Shared test setup. Tests only ever touch a temporary home, never the real backlog."""
import os
from pathlib import Path
import pwd
import subprocess
import sys

CLI = Path(__file__).resolve().parent / "furnace.py"


def refuse_real_state(env, *paths):
    """Fail before a command starts if it could reach the real home of this account."""
    # The account database, because tests replace HOME.
    real = Path(pwd.getpwuid(os.getuid()).pw_dir).resolve()
    for name in ("HOME", "XDG_STATE_HOME"):
        if not env.get(name):
            raise AssertionError(name + " must point to a temporary folder in tests")
    for path in (env["HOME"], env["XDG_STATE_HOME"], *paths):
        path = Path(path).resolve()
        if path == real or real in path.parents or path in real.parents:
            raise AssertionError("tests must not use the real home: " + str(path))


def run_cli(env, *args, state=None, **options):
    """Run the tracker from this checkout, only with a temporary home."""
    refuse_real_state(env, *([state] if state else []))
    location = ["--state-dir", str(state)] if state else []
    options = dict({"capture_output": True, "text": True, "timeout": 60}, **options)
    return subprocess.run([sys.executable, str(CLI), *location, *args], env=env, **options)
