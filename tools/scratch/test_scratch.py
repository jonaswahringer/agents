import json
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import unittest
from pathlib import Path

TOOL = Path(__file__).with_name("scratch")
GIT = {"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t",
       "GIT_COMMITTER_EMAIL": "t@example.com", "GIT_CONFIG_GLOBAL": "/dev/null"}


class ScratchTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.env = {**os.environ, **GIT, "HOME": str(self.root / "home"),
                    "PATH": os.path.dirname(sys.executable) + os.pathsep + os.environ["PATH"],
                    "XDG_CACHE_HOME": str(self.root / "cache"), "XDG_STATE_HOME": str(self.root / "state")}
        self.main = self.root / "main"
        self.git(self.root, "init", "-q", "-b", "main", str(self.main))
        self.git(self.main, "commit", "-q", "--allow-empty", "-m", "x")
        self.tree = self.worktree("tree")
        self.folder = self.dir(self.tree)

    def git(self, folder, *args):
        subprocess.run(["git", "-C", str(folder), *args], check=True, env=self.env, stdout=subprocess.DEVNULL)

    def worktree(self, name):
        path = self.root / "trees" / name
        self.git(self.main, "worktree", "add", "-q", "-b", name, str(path))
        return path

    def scratch(self, *args, cwd=None, code=0):
        result = subprocess.run([str(TOOL), *args], cwd=str(cwd or self.root), env=self.env,
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        self.assertEqual(result.returncode, code, result.stdout)
        return result.stdout

    def dir(self, tree):
        return Path(self.scratch("dir", cwd=tree).strip())

    def record(self, folder=None):
        return self.root / "state/agents/scratch/owners" / ((folder or self.folder).name + ".json")

    def retire(self, tree=None, folder=None):
        """The checkout went two days ago."""
        self.git(self.main, "worktree", "remove", "--force", str(tree or self.tree))
        path = self.record(folder)
        path.write_text(json.dumps({**json.loads(path.read_text()), "gone_since": time.time() - 2 * 86400}))

    def write(self, path, text="x"):
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(text if isinstance(text, bytes) else text.encode())
        return path

    def assertStays(self, why):
        self.assertIn(why, self.scratch("sweep", "--apply"))
        self.assertTrue(self.folder.is_dir())

    def test_one_folder_for_each_checkout(self):
        inside = self.tree / "deep"
        inside.mkdir()
        self.assertEqual(self.dir(inside), self.folder)
        self.assertNotEqual(self.dir(self.worktree("other")), self.folder)
        self.assertIn("--for", self.scratch("dir", code=1))
        self.assertTrue(Path(self.scratch("dir", "--for", str(self.root)).strip()).is_dir())
        self.assertIn(str(self.tree), self.scratch("list"))

    def test_it_stays_while_the_checkout_is_there(self):
        self.assertEqual(self.scratch("sweep", "--apply"), "")
        self.assertTrue(self.folder.is_dir())

    def test_a_removed_checkout_can_come_back(self):
        self.git(self.main, "worktree", "remove", str(self.tree))
        self.assertStays("less than a day ago")
        self.git(self.main, "worktree", "add", "-q", str(self.tree), "tree")
        self.scratch("sweep", "--apply")
        self.assertNotIn("gone_since", json.loads(self.record().read_text()))
        self.assertEqual(self.dir(self.tree), self.folder)

    def test_it_is_removed_and_its_text_saved(self):
        self.write(self.folder / "tools/build.sh", "echo hi\n")
        self.write(self.folder / "model.bin", b"\0" * 5000)
        self.write(self.folder / "node_modules/a/index.js")
        read_only = self.write(self.folder / "go/pkg/mod/x/x.go")
        read_only.chmod(0o400)
        read_only.parent.chmod(0o500)
        outside = self.write(self.root / "outside/file")
        (self.folder / "link").symlink_to(outside.parent)
        self.retire()
        self.assertIn("would be removed", self.scratch("sweep"))
        self.assertTrue(read_only.exists())
        self.assertIn("1 text files", self.scratch("sweep", "--apply"))
        self.assertFalse(self.folder.exists())
        self.assertFalse(self.record().exists())
        self.assertTrue(outside.exists())
        (archive,) = (self.root / "state/agents/scratch/saved").iterdir()
        self.assertEqual(archive.stat().st_mode & 0o777, 0o600)
        with tarfile.open(archive) as tar:
            self.assertEqual(tar.getnames(), ["tools/build.sh"])
            self.assertEqual(tar.extractfile("tools/build.sh").read(), b"echo hi\n")

    def test_a_removal_that_was_cut_off_is_finished(self):
        left = self.folder.with_name(".removing-old")
        self.write(left / "x")
        self.scratch("sweep")
        self.assertTrue(left.exists())
        self.scratch("sweep", "--apply")
        self.assertFalse(left.exists())

    def test_in_use(self):
        self.retire()
        process = subprocess.Popen(["sleep", "60"], cwd=str(self.folder))
        try:
            self.assertStays("in use")
        finally:
            process.kill()
            process.wait()

    def test_another_checkout_links_to_it(self):
        other = self.worktree("other")
        self.write(self.folder / "node_modules/a/index.js")
        (other / "app").mkdir()
        (other / "app/node_modules").symlink_to(self.folder / "node_modules")
        self.retire()
        self.assertStays("links to it")

    def test_uncommitted_changes(self):
        self.git(self.root, "clone", "-q", str(self.main), str(self.folder / "clone"))
        self.write(self.folder / "clone/new.py")
        self.retire()
        self.assertStays("uncommitted changes")

    def test_commits_that_are_nowhere_else(self):
        clone = self.folder / "clone"
        self.git(self.root, "clone", "-q", str(self.main), str(clone))
        self.git(clone, "commit", "-q", "--allow-empty", "-m", "mine")
        self.retire()
        self.assertStays("commits that are nowhere else")
        self.git(clone, "push", "-q", "origin", "HEAD:mine")
        self.assertIn("removed", self.scratch("sweep", "--apply"))

    def test_a_downloaded_repository_runs_nothing(self):
        self.retire()
        ran = self.root / "ran"
        more = self.write(self.root / "more", '[filter "x"]\n\tclean = "touch %s; cat"\n' % ran)
        for setting, value in {"filter.x.clean": "touch %s; cat" % ran, "core.fsmonitor": "touch %s" % ran,
                               "include.path": more, "remote.origin.promisor": "true"}.items():
            with self.subTest(setting):
                clone = self.folder / "clone"
                self.git(self.root, "clone", "-q", str(self.main), str(clone))
                self.write(clone / ".gitattributes", "* filter=x\n")
                self.write(clone / "file", "one")
                self.git(clone, "add", ".")
                self.git(clone, "commit", "-q", "-m", "x")
                self.git(clone, "push", "-q", "-f", "origin", "HEAD:pushed")
                self.git(clone, "config", setting, str(value))
                self.write(clone / "file", "two")  # as long as before, so git has to read it
                self.assertStays("can run programs in %s: %s" % (clone, setting))
                self.assertFalse(ran.exists())
                shutil.rmtree(clone)

    def test_a_submodule(self):
        clone = self.folder / "clone"
        self.git(self.root, "clone", "-q", str(self.main), str(clone))
        self.git(clone, "-c", "protocol.file.allow=always", "submodule", "add", "-q", str(self.main), "sub")
        self.git(clone, "commit", "-q", "-m", "x")
        self.git(clone, "push", "-q", "origin", "HEAD:pushed")
        self.git(clone / "sub", "commit", "-q", "--allow-empty", "-m", "mine")
        self.git(clone / "sub", "branch", "mine")
        self.git(clone, "update-index", "--assume-unchanged", "sub")
        self.retire()
        self.assertStays("commits that are nowhere else")

    def test_a_bare_repository(self):
        self.git(self.root, "clone", "-q", "--bare", str(self.main), str(self.folder / "bare.git"))
        self.retire()
        self.assertStays("may be nowhere else")

    def test_a_worktree_in_it(self):
        tree = self.folder / "base"
        self.git(self.main, "worktree", "add", "-q", "--detach", str(tree))
        self.git(tree, "commit", "-q", "--allow-empty", "-m", "mine")
        self.retire()
        self.assertStays("commits that are nowhere else")
        self.git(tree, "branch", "kept")
        self.assertIn("removed", self.scratch("sweep", "--apply"))

    def test_nobody_knows_whose_it_is(self):
        self.record().unlink()
        self.assertStays("nobody knows whose it is")

    def test_a_drive_that_is_not_there(self):
        self.record().write_text(json.dumps({"owner": "/Volumes/not-there/tree", "repository": None}))
        self.assertStays("drive that is not there")

    def test_the_warning_comes_once(self):
        said = self.root / "said"
        warn = ["sweep", "--apply", "--warn-below", "1000000", "--notify", """sh -c 'echo "$0" >> "%s"'""" % said]
        self.assertIn("free", self.scratch(*warn))
        self.assertEqual(self.scratch(*warn), "")
        self.assertEqual(len(said.read_text().splitlines()), 1)
        self.scratch("sweep", "--apply", "--warn-below", "0")
        self.scratch(*warn)
        self.assertEqual(len(said.read_text().splitlines()), 2)


if __name__ == "__main__":
    unittest.main()
