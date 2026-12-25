"""What a repository is called on every machine: its Git remote without credentials."""
import os
from pathlib import Path
import re
import subprocess
from typing import NamedTuple, Optional
from urllib.parse import urlsplit

DEFAULT_PORTS = {"ssh": 22, "git": 9418, "http": 80, "https": 443}
IGNORES_CASE = {"github.com", "gitlab.com", "bitbucket.org"}
# GitHub's address for SSH through the HTTPS port.
ALIASES = {"ssh.github.com:443": "github.com", "ssh.github.com": "github.com"}
HOST = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]*")
SCP_FORM = re.compile(r"(?:[^@/\s]+@)?([^:/@\s]+):(?!//)(.+)")


class Repo(NamedTuple):
    """A checkout on this machine. Without a path, the note says why there is none."""
    path: Optional[str] = None
    identity: Optional[str] = None
    note: Optional[str] = None


def normalise(url):
    """Return host/owner/name for a remote URL, or None for local paths and unusable ones."""
    url = (url or "").strip()
    if not url or any(ord(char) < 33 or ord(char) == 127 for char in url):
        return None
    port = None
    if "://" in url:
        try:
            parts = urlsplit(url)
            host, port, path = parts.hostname, parts.port, parts.path
        except ValueError:
            return None
        if parts.scheme not in DEFAULT_PORTS:
            return None
        if port == DEFAULT_PORTS[parts.scheme]:
            port = None
    else:
        match = SCP_FORM.fullmatch(url)
        if not match:
            return None
        host, path = match.groups()
        path = re.split(r"[?#]", path)[0]
    path = re.sub(r"/+", "/", path).strip("/")
    path = path[:-4] if path.endswith(".git") else path
    if not HOST.fullmatch(host or "") or not path or "@" in path:
        return None
    host = host.lower() + (":" + str(port) if port else "")
    host = ALIASES.get(host, host)
    return host + "/" + (path.lower() if host in IGNORES_CASE else path)


def is_identity(value):
    return isinstance(value, str) and normalise("https://" + value) == value


def _git(path, *args):
    # GIT_DIR and friends would answer for another repository, for example inside a hook.
    env = {name: value for name, value in os.environ.items() if not name.startswith("GIT_")}
    try:
        done = subprocess.run(["git", "-C", str(path), *args], env=env, stdin=subprocess.DEVNULL,
                              capture_output=True, text=True, errors="replace", timeout=10)
    except (OSError, subprocess.TimeoutExpired):
        return None
    return done.stdout.rstrip("\n") if done.returncode == 0 else None


def identity_of(path):
    """The identity of the repository whose top folder is `path`."""
    top = _git(path, "rev-parse", "--show-toplevel")
    if not top or Path(top).resolve() != Path(path).resolve():
        return None
    remotes = (_git(path, "remote") or "").split("\n")
    name = "origin" if "origin" in remotes else remotes[0] if len(remotes) == 1 else ""
    return normalise(_git(path, "remote", "get-url", name)) if name else None


def on_this_machine(path, state):
    """Check a folder given on this machine. Any folder works; a Git remote adds the identity."""
    folder = Path(path).expanduser().resolve(strict=True)
    if not folder.is_dir():
        raise ValueError("repo must be a directory")
    if Path(state).resolve().is_relative_to(folder):
        raise ValueError("private state must live outside the work repository")
    return Repo(str(folder), identity_of(folder))


def describe(path, state):
    """What another machine needs to find the same repository. See checkouts.resolve."""
    if not Path(path).expanduser().exists():
        return {"path": str(path), "found": False, "identity": None}
    repo = on_this_machine(path, state)
    return {"path": repo.path, "found": True, "identity": repo.identity}
