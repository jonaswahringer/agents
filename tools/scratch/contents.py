"""What is in a folder: who uses it, what exists nowhere else, and its removal."""

import os
import re
import shutil
import stat
import subprocess
import tarfile
from pathlib import Path

# Installed packages and build output. Nothing in them was written by hand.
REBUILDABLE = {
    "node_modules", "site-packages", "Pods", "DerivedData", "__pycache__",
    ".venv", "venv", ".next", ".turbo", ".gradle", ".cache",
}
CACHE_TAG = b"Signature: 8a477f597d28d172789f06886806bc55"  # https://bford.info/cachedir/
MAX_TEXT_FILE = 1024 * 1024
MAX_ARCHIVE = 200 * 1024 * 1024
LINK_DEPTH = 5


class Kept(Exception):
    """The folder has to stay, and this is why."""


def is_rebuildable(folder):
    if folder.name in REBUILDABLE or (folder.name == "mod" and folder.parent.name == "pkg"):
        return True
    if (folder / "pyvenv.cfg").is_file():
        return True
    try:
        with open(folder / "CACHEDIR.TAG", "rb") as tag:
            return tag.read(len(CACHE_TAG)) == CACHE_TAG
    except OSError:
        return False


def refuse_errors(error):
    raise Kept("cannot read %s" % error.filename)


def walk(folder):
    """Like os.walk, without what can be rebuilt. An unreadable folder is an error."""
    for parent, folders, files in os.walk(folder, onerror=refuse_errors):
        parent = Path(parent)
        folders[:] = [name for name in folders
                      if (parent / name).is_symlink() or not is_rebuildable(parent / name)]
        yield parent, folders, files


def size(folder):
    total = 0
    for parent, _, files in os.walk(folder):
        for name in files:
            try:
                total += os.lstat(os.path.join(parent, name)).st_blocks * 512
            except OSError:
                pass
    return total


def within(path, folder):
    return path == folder or path.startswith(folder + os.sep)


# --- In use -----------------------------------------------------------------

def open_paths():
    """Every path that a process of this user has open or works in."""
    if os.path.isdir("/proc/self/fd"):
        paths = set()
        for process in Path("/proc").glob("[0-9]*"):
            for link in [process / "cwd", process / "exe", *list_or_none(process / "fd")]:
                try:
                    paths.add(os.readlink(link))
                except OSError:
                    pass
        return paths
    try:
        # lsof also exits with 1 when it could not look at some process.
        out = subprocess.run(["lsof", "-nP", "-w", "-u", str(os.getuid()), "-Fn"],
                             stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=60).stdout
    except (OSError, subprocess.TimeoutExpired):
        out = b""
    if not out:
        raise Kept("cannot tell whether it is in use")
    return {os.fsdecode(line[1:]) for line in out.splitlines() if line.startswith(b"n/")}


def list_or_none(folder):
    try:
        return list(folder.iterdir())
    except OSError:
        return []


def link_into(folder, places):
    """The first symbolic link in one of these places that leads into the folder."""
    target = os.path.realpath(folder)
    for place in places:
        for parent, folders, files in os.walk(place):
            depth = len(Path(parent).relative_to(place).parts)
            for name in folders + files:
                path = os.path.join(parent, name)
                if os.path.islink(path) and within(os.path.realpath(path), target):
                    return path
            folders[:] = [name for name in folders
                          if depth < LINK_DEPTH and name not in REBUILDABLE and name != ".git"]
    return None


# --- What exists nowhere else -------------------------------------------------

# Git settings that run nothing. A repository in the folder can come from anywhere,
# and git runs commands that its settings name, such as filters. So any setting that
# is not one of these keeps the folder.
HARMLESS_SETTING = re.compile(
    r"core\.(repositoryformatversion|filemode|bare|logallrefupdates|ignorecase|precomposeunicode"
    r"|symlinks|worktree|autocrlf|eol|hookspath)"
    r"|extensions\.(objectformat|refstorage|worktreeconfig)|init\.defaultbranch"
    r"|(remote|branch|submodule)\..*\.(url|pushurl|fetch|tagopt|remote|merge|rebase|active)"
    r"|submodule\.active|user\.(name|email)|pull\.rebase", re.DOTALL)


def git(folder, *args):
    result = subprocess.run(["git", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.devnull,
                             "-C", str(folder), *args],
                            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                            env={**os.environ, "GIT_OPTIONAL_LOCKS": "0"})
    if result.returncode:
        raise Kept("git cannot read %s" % folder)
    return result.stdout.strip()


def git_folders(checkout):
    """The checkout's own git folder, and the one that has its commits."""
    own = checkout / ".git"
    try:
        if own.is_file():
            own = checkout / own.read_text().split("gitdir:", 1)[1].strip()
        common = own / "commondir"
        return own, own / common.read_text().strip() if common.is_file() else own
    except (OSError, ValueError, IndexError) as error:
        raise Kept("git cannot read %s" % checkout) from error


def check_settings(checkout, *folders):
    for path in {folder / name for folder in folders for name in ("config", "config.worktree")}:
        if not path.is_file():
            continue
        # Read as a plain file, away from the repository, so none of it applies yet.
        names = git("/", "config", "--file", str(path.resolve()), "--no-includes", "--name-only", "-z", "--list")
        for name in filter(None, os.fsdecode(names).split("\0")):
            if not HARMLESS_SETTING.fullmatch(name):
                raise Kept("git settings that can run programs in %s: %s" % (checkout, name))


def check_repositories(folder):
    """Raises Kept when a repository in the folder has work that is only there."""
    for parent, folders, files in walk(folder):
        if {"objects", "refs"} <= set(folders) and "HEAD" in files:  # a bare repository
            folders[:] = []
            check_settings(parent, parent)
            if git(parent, "rev-list", "-1", "--all", "--not", "--remotes"):
                raise Kept("commits that may be nowhere else in %s" % parent)
            continue
        if ".git" not in folders + files:
            continue
        if ".git" in folders:
            folders.remove(".git")
        own, common = git_folders(parent)
        check_settings(parent, own, common)
        # A submodule is a repository of its own here. Its changes are found there.
        if git(parent, "status", "--porcelain", "--ignore-submodules=dirty"):
            raise Kept("uncommitted changes in %s" % parent)
        # The branches of a worktree stay when its repository is somewhere else.
        stays = not within(os.path.realpath(common), os.path.realpath(folder))
        mine = ["HEAD"] if stays else ["--all"]
        saved = ["--branches", "--tags", "--remotes"] if stays else ["--remotes"]
        if git(parent, "rev-list", "-1", *mine, "--not", *saved):
            raise Kept("commits that are nowhere else in %s" % parent)


def text_files(folder):
    """Small text files, which can be somebody's work: scripts, notes, sources, results."""
    for parent, folders, files in walk(folder):
        if ".git" in folders:
            folders.remove(".git")
        for name in files:
            path = parent / name
            info = path.lstat()
            if not stat.S_ISREG(info.st_mode) or not 0 < info.st_size <= MAX_TEXT_FILE:
                continue
            try:
                text = path.read_bytes()
            except OSError as error:
                raise Kept("cannot read %s" % path) from error
            if b"\0" not in text:
                yield path, info.st_size


def save_text(folder, archive):
    """Packs the text files, and returns how many there were."""
    found = list(text_files(folder))
    if not found:
        return 0
    if sum(length for _, length in found) > MAX_ARCHIVE:
        raise Kept("more text files than an archive should hold")
    archive.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    half = archive.with_name(archive.name + ".new")
    with open(os.open(half, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "wb") as raw:
        with tarfile.open(fileobj=raw, mode="w:gz") as tar:
            for path, _ in found:
                tar.add(path, arcname=str(path.relative_to(folder)), recursive=False)
    with tarfile.open(half) as tar:
        members = tar.getmembers()
        if len(members) != len(found):
            raise Kept("its archive is not complete")
        for (path, _), member in zip(found, members):
            packed = tar.extractfile(member)
            if packed is None or packed.read() != path.read_bytes():
                raise Kept("%s changed while it was saved" % path)
    os.replace(half, archive)
    return len(found)


# --- Removal ------------------------------------------------------------------

def remove(folder):
    """Removes a folder, also what is read-only, such as Go's module cache."""
    for parent, folders, _ in os.walk(folder):
        os.chmod(parent, 0o700)
        for name in folders:
            path = os.path.join(parent, name)
            if not os.path.islink(path):
                os.chmod(path, 0o700)
    shutil.rmtree(folder)
