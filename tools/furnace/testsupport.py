"""Shared test setup. Tests only ever touch a temporary home, never the real backlog."""
import json
import os
from pathlib import Path
import pwd
import shlex
import shutil
import subprocess
import sys
import tempfile
import unittest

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


def git(folder, *args):
    """Git without the settings of this account or a surrounding hook."""
    env = {name: value for name, value in os.environ.items() if not name.startswith("GIT_")}
    env.update(GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1", GIT_AUTHOR_NAME="Test", GIT_AUTHOR_EMAIL="test@example.com",
               GIT_COMMITTER_NAME="Test", GIT_COMMITTER_EMAIL="test@example.com")
    subprocess.run(["git", "-C", str(folder), *args], env=env, check=True, capture_output=True)


def checkout(folder, remote=None):
    folder.mkdir(parents=True)
    git(folder, "init", "-q")
    if remote:
        git(folder, "remote", "add", "origin", remote)
    return folder


class TwoMachines(unittest.TestCase):
    """A host and a second machine, each with its own temporary home, joined by a fake ssh."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory(prefix="furnace machines ")
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.host_home, self.laptop_home, programs = self.root / "host-home", self.root / "laptop", self.root / "programs"
        for folder in (self.host_home / ".local/bin", self.laptop_home, programs):
            folder.mkdir(parents=True)
        self._program(programs / "ssh", str(Path(__file__).with_name("fake_ssh.py")))
        # The launcher runs `python3`; keep the version under test.
        self._program(programs / "python3")
        (self.host_home / ".local/bin/furnace").symlink_to(CLI.with_name("furnace"))
        path = str(programs) + os.pathsep + os.environ["PATH"]
        if shutil.which("ssh", path=path) != str(programs / "ssh"):
            raise AssertionError("tests must not use the real ssh")
        base = {name: value for name, value in os.environ.items() if not name.startswith("GIT_")}
        base.update(PATH=path, FAKE_SSH=str(self.root), GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1")
        self.host_env, self.laptop_env = (dict(base, HOME=str(home), XDG_STATE_HOME=str(home / ".local/state"))
                                          for home in (self.host_home, self.laptop_home))
        self.host_state, self.laptop_state = (home / ".local/state/agents/furnace" for home in (self.host_home, self.laptop_home))
        self.network("ok")

    @staticmethod
    def _program(path, *args):
        path.write_text("#!/bin/sh\nexec " + " ".join(shlex.quote(word) for word in (sys.executable, *args)) + ' "$@"\n')
        path.chmod(0o755)

    def network(self, *modes):
        """What happens to the next connections; the last mode stays."""
        (self.root / "mode").write_text(json.dumps(modes))

    def connections(self):
        calls = self.root / "calls.jsonl"
        return [json.loads(line) for line in calls.read_text().splitlines()] if calls.exists() else []

    def _run(self, env, args, ok):
        result = run_cli(env, *args)
        self.assertEqual(result.returncode, 0 if ok else 1, result.stdout + result.stderr)
        self.assertNotIn("Traceback", result.stderr)
        self.said = result.stderr
        return json.loads(result.stdout) if ok else result.stderr

    def host(self, *args, ok=True):
        return self._run(self.host_env, args, ok)

    def laptop(self, *args, ok=True):
        return self._run(self.laptop_env, args, ok)

    def join(self):
        return self.laptop("host", "set", "mini")

    def checkpoint_file(self, **result):
        path = self.laptop_home / "checkpoint.json"
        path.write_text(json.dumps(result))
        return str(path)
