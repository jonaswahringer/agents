"""One backlog on two machines, with a real server behind a fake Tailscale. Nothing leaves this machine."""
import http.client
import json
import os
import pwd
import subprocess
import sys
import threading
import unittest
from unittest import mock

from fake_tailscale import LOGIN
from testsupport import CLI, TwoMachines, checkout, git, run_cli
from tracker import checkouts, importer, protocol, repos, server
from tracker.connection import check_address
from tracker.store import Store

REMOTE = "git@github.com:example/garden.git"


def without(items, *names):
    return [{k: v for k, v in item.items() if k not in names} for item in items]


class ReadyWork:
    def ready_on_host(self, title="Repair reconnect", name="garden"):
        repo = self.host_home / "Projects" / name
        if not repo.exists():
            checkout(repo, "git@github.com:example/" + name + ".git")
        return self.host("add", title, "--repo", str(repo), "--done-when", "Regression passes", "--ready")


class SharedBacklogTests(ReadyWork, TwoMachines):
    def assert_same_everywhere(self):
        self.assertEqual(self.host("list"), self.laptop("list"))

    def test_both_machines_see_the_same_items_after_every_change(self):
        self.join()
        self.ready_on_host()
        self.assert_same_everywhere()
        idea = self.laptop("add", "Größere Schrift 🌱", "--brief", "two\nlines")
        self.assert_same_everywhere()
        mine = checkout(self.laptop_home / "code/garden", "https://github.com/example/garden")
        self.laptop("edit", idea["id"], "--priority", "5", "--repo", str(mine), "--done-when", "Readable", "--status", "ready")
        self.assert_same_everywhere()
        claimed = self.laptop("claim", "--owner", "laptop thread")
        self.assertEqual((claimed["id"], claimed["status"]), (idea["id"], "running"))
        self.assert_same_everywhere()
        file = self.checkpoint_file(summary="Larger", checks="passed")
        self.laptop("checkpoint", idea["id"], "--run", claimed["run_id"], "--status", "review", "--file", file)
        self.assert_same_everywhere()
        self.assertEqual(self.host("show", idea["id"]), self.laptop("show", idea["id"]))
        self.assertEqual(self.host("show", idea["id"])["result"]["checks"], "passed")
        host_report, laptop_report = (run_cli(env, "report").stdout for env in (self.host_env, self.laptop_env))
        self.assertEqual(host_report.replace("Recorded on this machine.", "Recorded on 127.0.0.1."), laptop_report)
        self.assertFalse((self.laptop_state / "furnace.sqlite3").exists())

    def test_two_machines_claiming_one_repository_get_one_winner(self):
        self.join()
        for round_number in range(5):
            first, second = self.ready_on_host("First"), self.ready_on_host("Second")
            outcomes = {}
            start = threading.Barrier(2)

            def claim(name, env, key):
                start.wait()
                outcomes[name] = run_cli(env, "claim", key, "--owner", name)

            threads = [threading.Thread(target=claim, args=args) for args in
                       (("host", self.host_env, first["id"]), ("laptop", self.laptop_env, second["id"]))]
            [thread.start() for thread in threads]
            [thread.join() for thread in threads]
            self.assertEqual(sorted(done.returncode for done in outcomes.values()), [0, 1],
                             [done.stderr for done in outcomes.values()])
            running = [item for item in self.host("list") if item["status"] == "running"]
            self.assertEqual(len(running), 1)
            file = self.checkpoint_file(summary="next round")
            self.laptop("checkpoint", running[0]["id"], "--run", running[0]["run_id"], "--status", "done", "--file", file)
            for item in (first, second):
                if item["id"] != running[0]["id"]:
                    self.host("edit", item["id"], "--status", "dropped")

    def test_errors_from_the_host_read_like_local_ones(self):
        self.join()
        item = self.ready_on_host()
        self.assertIn("item not found: nope", self.laptop("show", "nope", ok=False))
        self.assertIn("item not found: nope", self.laptop("edit", "nope", "--title", "x", ok=False))
        file = self.checkpoint_file(summary="Not mine")
        self.assertIn("does not own", self.laptop("checkpoint", item["id"], "--run", "wrong", "--status", "done", "--file", file, ok=False))
        self.assertIn("title must not be empty", self.laptop("add", " ", ok=False))
        self.assertIn("ready work needs", self.laptop("add", "x", "--ready", ok=False))
        self.assertEqual(self.laptop("sync")["waiting"], [])


class OfflineTests(ReadyWork, TwoMachines):
    def test_ideas_wait_and_arrive_once_while_reading_uses_the_last_copy(self):
        self.join()
        kept = self.laptop("add", "Already there")
        self.network("offline")
        idea = self.laptop("add", "On the train", "--brief", "tunnel")
        self.assertTrue(idea["waiting_to_send"])
        self.assertIn("will be sent", self.said)
        listed = self.laptop("list")
        self.assertIn("last copy", self.said)
        self.assertEqual([item["title"] for item in listed], ["Already there", "On the train"])
        self.assertIn("old, taken", listed[0]["offline_copy"])
        self.assertEqual(self.laptop("show", kept["id"])["history"][0]["event"], "added")
        self.assertIn("old, taken", self.laptop("show", kept["id"])["offline_copy"])
        report = run_cli(self.laptop_env, "report").stdout
        self.assertIn("Last copy from 127.0.0.1, ", report)
        self.assertIn("(not sent yet)", report)
        self.assertIn("1 ideas are waiting", self.laptop("sync", ok=False))
        self.network("ok")
        self.assertEqual(self.laptop("sync")["sent"], [idea["id"]])
        self.assertEqual(self.laptop("sync")["sent"], [])
        there = self.host("show", idea["id"])
        self.assertEqual((there["brief"], there["created"]), ("tunnel", idea["created"]))
        self.assertEqual(self.host("list"), self.laptop("list"))

    def test_a_lost_reply_or_a_cut_request_never_doubles_or_drops_an_idea(self):
        self.join()
        for mode in ("lost-reply:1", "lost-request"):
            self.network(mode, mode, "ok")
            idea = self.laptop("add", "Idea " + mode)
            self.assertTrue(idea["waiting_to_send"])
            self.laptop("sync", ok=False)
            self.laptop("list")
            self.assertEqual([item["title"] for item in self.host("list")].count("Idea " + mode), 1)
            events = [entry["event"] for entry in self.host("show", idea["id"])["history"]]
            self.assertEqual(events, ["added"])
        self.assertEqual(self.laptop("sync")["waiting"], [])

    def test_parallel_commands_send_a_waiting_idea_once(self):
        self.join()
        self.network("offline")
        ideas = [self.laptop("add", "Idea " + str(number))["id"] for number in range(3)]
        self.network("ok")
        running = [subprocess.Popen([sys.executable, str(CLI), "sync"], env=self.laptop_env, stdout=subprocess.PIPE,
                                    stderr=subprocess.PIPE) for _ in range(4)]
        for process in running:
            _, errors = process.communicate(timeout=60)
            self.assertEqual(process.returncode, 0, errors)
        self.assertEqual(sorted(item["id"] for item in self.host("list")), sorted(ideas))

    def test_claims_checkpoints_and_edits_fail_offline_and_change_nothing(self):
        self.join()
        waiting, active = self.ready_on_host("Waiting", "one"), self.ready_on_host("Active", "two")
        run = self.laptop("claim", active["id"], "--owner", "laptop")["run_id"]
        before = self.host("list"), self.host("show", active["id"])
        file = self.checkpoint_file(summary="Done")
        commands = (["claim", waiting["id"], "--owner", "x"], ["claim", "--owner", "x"], ["edit", waiting["id"], "--title", "x"],
                    ["checkpoint", active["id"], "--run", run, "--status", "done", "--file", file],
                    ["clear-resume", active["id"], "--run", run, "--reviewed"], ["import", "--apply"])
        for mode in ("offline", "no-server"):
            self.network(mode)
            for command in commands:
                self.assertIn("nothing was changed", self.laptop(*command, ok=False), command)
        self.assertIn("server there is not running", self.said)
        self.network("ok")
        self.assertEqual(self.laptop("sync")["sent"], [])
        self.assertEqual((self.host("list"), self.host("show", active["id"])), before)

    def test_a_claim_with_a_lost_reply_is_asked_again_and_stays_one_claim(self):
        self.join()
        item = self.ready_on_host()
        self.network("lost-reply:1", "ok")
        claimed = self.laptop("claim", item["id"], "--owner", "laptop")
        there = self.host("show", item["id"])
        self.assertEqual([run["id"] for run in there["runs"]], [claimed["run_id"]])
        self.assertEqual([entry["event"] for entry in there["history"]], ["added", "claimed"])

    def test_an_unknown_outcome_is_never_reported_as_nothing_changed(self):
        self.join()
        item = self.ready_on_host()
        self.network("lost-reply:1", "offline")
        error = self.laptop("claim", item["id"], "--owner", "laptop", ok=False)
        self.network("ok")
        run = self.host("show", item["id"])["run_id"]
        self.assertIn("may have recorded this claim as run " + run, error)
        self.network("lost-reply:1")
        file = self.checkpoint_file(summary="Done")
        error = self.laptop("checkpoint", item["id"], "--run", run, "--status", "done", "--file", file, ok=False)
        self.assertIn("may have been saved", error)
        self.assertNotIn("nothing was changed", error)
        self.assertEqual(self.host("show", item["id"])["status"], "done")

    def test_no_copy_yet_is_an_error_not_an_empty_backlog(self):
        self.join()
        (self.laptop_state / "last-copy.json").unlink()
        self.network("offline")
        self.assertIn("no copy of its backlog", self.laptop("list", ok=False))

    def test_an_unsent_idea_can_be_discarded(self):
        self.join()
        self.network("offline")
        idea = self.laptop("add", "Never mind")
        self.laptop("sync", "--discard", idea["id"])
        self.assertIn("no unsent idea", self.laptop("sync", "--discard", idea["id"], ok=False))
        self.network("ok")
        self.laptop("sync")
        self.assertEqual(self.host("list"), [])


class SafetyTests(TwoMachines):
    HOSTILE = ("$(touch PWNED)", "`touch PWNED`", "'; touch PWNED; '", '"; touch PWNED; "', "a\ntouch PWNED\n", "| touch PWNED",
               "&& touch PWNED", "--ready", "-oProxyCommand=touch PWNED", "\\'$(touch PWNED)\\'", "%s %n \x07 \u2028", "{\"operation\": \"claim\"}")

    def test_hostile_text_arrives_as_text_and_runs_nothing(self):
        self.join()
        for number, text in enumerate(self.HOSTILE):
            folder = checkout(self.laptop_home / "code" / str(number) / text.replace("/", "_"), "git@github.com:example/none.git")
            item = self.laptop("add", "--brief=" + text, "--done-when=" + text, "--repo", str(folder), "--", text)
            there = self.host("show", item["id"])
            self.assertEqual((there["title"], there["brief"], there["done_when"]), (text, text, text))
            self.laptop("edit", "--title=" + text + "!", "--", item["id"])
            self.laptop("show", "--", text, ok=False)
            self.laptop("claim", "--owner=" + text, "--", text, ok=False)
        self.assertEqual([str(path) for path in self.root.rglob("PWNED")], [])
        self.assertFalse(os.path.exists("PWNED"))
        self.assertNotIn("PWNED", self.log.read_text())

    def test_the_host_checks_edits_itself(self):
        with Store(self.host_state) as store:
            key = store.add("Idea")["id"]
            for changes in ({"status": "running"}, {"run_id": "x"}, {"title='x' --": "y"}):
                with self.assertRaisesRegex(ValueError, "can't change this"):
                    store.edit(key, changes)

    def test_only_a_plain_secure_address_is_a_host(self):
        for address in ("mini", "http://mini.example.ts.net:8776", "https://me:secret@mini", "https://mini/path", "https://mini?x=1",
                        "https://mini:port", "https://", "file:///etc/passwd", "https://mi ni", "https://mini\nx", "-x", ""):
            self.assertIn("host must be an address", self.laptop("host", "set", "--", address, ok=False), address)
        self.assertEqual(self.tailscale.connections, 0)
        self.assertEqual(check_address("https://Mini.example.ts.net:8776/"), "https://mini.example.ts.net:8776")

    def test_only_allowed_logins_can_read_or_change_anything(self):
        self.join()
        self.host("add", "Secret plan")
        for mode, reason in (("login:other@example.com", "other@example.com is not allowed"), ("tagged", "did not say who is calling")):
            self.network(mode)
            for command in (["list"], ["claim", "--owner", "x"], ["host", "set", self.address]):
                error = self.laptop(*command, ok=False)
                self.assertIn(reason, error)
                self.assertNotIn("Secret plan", error)
        self.network("login:" + LOGIN.upper())
        self.assertEqual(len(self.laptop("list")), 1)

    def direct(self, method, body=None, path=None, **headers):
        """Ask the server itself, without the fake Tailscale."""
        path = "/" + self.tailscale.key + protocol.PATH if path is None else path
        headers = {name.replace("_", "-"): value for name, value in headers.items()}
        connection = http.client.HTTPConnection("127.0.0.1", self.tailscale.furnace_port, timeout=10)
        self.addCleanup(connection.close)
        connection.request(method, path, body, headers)
        response = connection.getresponse()
        return response.status, response.read()

    def test_the_server_refuses_what_a_furnace_command_never_sends(self):
        named = {"Tailscale_User_Login": LOGIN}
        json_type = {"Content_Type": protocol.CONTENT_TYPE}
        add = protocol.encode({"operation": "add", "fields": {"idea": {
            "id": "a", "title": "Forged", "brief": "", "done_when": "", "priority": 0, "ready": False, "repo": None, "created": "2026"}}})
        self.assertEqual(self.direct("GET")[0], 403)
        self.assertEqual(self.direct("POST", add, **json_type)[0], 403)
        # A web page can send this type to any address without asking.
        self.assertEqual(self.direct("POST", add, Content_Type="text/plain", **named)[0], 415)
        self.assertEqual(self.direct("OPTIONS", Origin="https://example.com", **named)[0], 501)
        self.assertEqual(self.direct("GET", path="/", **named)[0], 404)
        self.assertEqual(self.direct("POST", b"", Content_Length=str(protocol.MAX_BODY + 1), **json_type, **named)[0], 413)
        self.assertEqual(self.direct("POST", b"", Content_Length="-1", **json_type, **named)[0], 411)
        self.assertEqual(self.host("list"), [])
        for body in (b"not json", b"[]", b"{}", b'{"operation": "close", "fields": {}}', b'{"operation": ["add"], "fields": {}}',
                     b'{"operation": "snapshot", "fields": {"x": 1}}', b'{"operation": "claim", "fields": null}'):
            status, reply = self.direct("POST", body, **json_type, **named)
            self.assertEqual((status, json.loads(reply)["ok"]), (200, False), body)
        self.assertEqual(self.direct("POST", add, **json_type, **named)[0], 200)
        self.assertEqual(len(self.host("list")), 1)
        self.assertNotIn("Traceback", self.log.read_text())

    def test_a_program_on_the_host_can_not_pose_as_an_allowed_login(self):
        self.host("add", "Secret plan")
        key, sent = self.tailscale.key, protocol.encode({"operation": "snapshot", "fields": {}})
        for path in (protocol.PATH, "/", "/" + protocol.PATH, "/" + key, "/" + key[:-1] + protocol.PATH, "/wrong" + protocol.PATH):
            for method, body in (("GET", None), ("POST", sent)):
                status, reply = self.direct(method, body, path, Tailscale_User_Login=LOGIN, Content_Type=protocol.CONTENT_TYPE)
                self.assertEqual(status, 404, path)
                self.assertNotIn(b"Secret plan", reply)
                self.assertNotIn(key.encode(), reply)
        self.assertNotIn(key, self.log.read_text())
        self.assertEqual((self.host_state / "server-key").stat().st_mode & 0o077, 0)

    def test_a_server_published_without_its_key_is_explained_and_the_key_stays(self):
        key, self.tailscale.key = self.tailscale.key, "x"
        self.assertIn("without the server's key", self.laptop("host", "set", self.address, ok=False))
        self.tailscale.furnace_port, self.tailscale.key = self.start_server(), key
        self.join()

    def test_the_server_only_listens_on_loopback(self):
        self.assertEqual(server.ADDRESS, "127.0.0.1")
        self.assertIn("answering on http://127.0.0.1:", self.log.read_text())

    def test_the_server_starts_without_looking_up_a_name(self):
        with mock.patch("socket.getfqdn", side_effect=AssertionError("a name lookup can take 35 seconds")):
            with server.Server(0, [LOGIN], "k" * 32, None) as started:
                self.assertEqual(started.server_address, (server.ADDRESS, started.server_port))

    def test_the_log_names_the_change_but_no_texts(self):
        self.join()
        self.laptop("add", "Private title")
        self.laptop("claim", "nope", "--owner", "x", ok=False)
        log = self.log.read_text()
        self.assertIn(LOGIN + " add ok", log)
        self.assertIn(LOGIN + " claim refused", log)
        self.assertNotIn("Private title", log)

    def test_private_files_are_only_readable_by_the_user(self):
        self.join()
        self.network("offline")
        self.laptop("add", "Private")
        files = [path for path in self.laptop_state.rglob("*")]
        self.assertGreaterEqual(len(files), 4)
        for path in [self.laptop_state, *files]:
            self.assertEqual(path.stat().st_mode & 0o077, 0, path)


class ConnectionTests(TwoMachines):
    def test_setup_is_saved_only_after_the_host_answered(self):
        self.network("offline")
        self.assertIn("nothing was changed", self.laptop("host", "set", self.address, ok=False))
        self.assertIsNone(self.laptop("host")["host"])
        self.assertIn("no host is set", self.laptop("sync", ok=False))
        self.network("elsewhere")
        self.assertIn("no Furnace server answers", self.laptop("host", "set", self.address, ok=False))
        self.assertIsNone(self.laptop("host")["host"])
        self.network("ok")
        self.join()
        self.assertEqual(self.laptop("host")["host"], self.address)

    def test_one_command_uses_one_connection(self):
        self.join()
        before = self.tailscale.connections, len(self.tailscale.requests)
        self.laptop("add", "Idea")
        self.assertEqual((self.tailscale.connections - before[0], len(self.tailscale.requests) - before[1]), (1, 2))

    def test_the_server_keeps_no_backlog_in_memory(self):
        self.join()
        self.host("add", "Made on the host")
        self.assertEqual(len(self.laptop("list")), 1)
        self.tailscale.furnace_port = self.start_server()
        self.assertEqual(len(self.laptop("list")), 1)

    def test_a_different_protocol_names_the_machine_to_update_and_sends_nothing(self):
        self.join()
        self.network("protocol-99")
        for command in (["list"], ["claim", "--owner", "x"], ["sync"]):
            self.assertIn("Run `agents update` on this machine", self.laptop(*command, ok=False))
        self.assertTrue(self.laptop("add", "Kept")["waiting_to_send"])
        self.assertEqual(self.host("list"), [])
        self.network("ok")
        self.laptop("sync")
        self.assertEqual(self.host("list")[0]["title"], "Kept")

    def test_a_machine_that_uses_a_host_does_not_serve_others(self):
        self.join()
        self.assertIn("uses the backlog on " + self.address, self.laptop("serve", "--allow", LOGIN, "--port", "0", ok=False))
        self.assertIn("run this command there", self.laptop("checkouts", ok=False))

    def test_going_back_keeps_the_own_backlog_and_unsent_ideas(self):
        own = self.laptop("add", "From before")
        self.assertIn("1 items of its own", self.join() and self.said)
        self.assertEqual(self.laptop("list"), [])
        self.network("offline")
        mine = checkout(self.laptop_home / "garden", REMOTE)
        idea = self.laptop("add", "Unsent", "--repo", str(mine), "--done-when", "x", "--ready")
        self.assertEqual(self.laptop("host", "clear")["moved"], [idea["id"]])
        after = self.laptop("list")
        self.assertEqual({item["id"] for item in after}, {own["id"], idea["id"]})
        self.assertEqual(self.laptop("show", idea["id"])["repo"], str(mine))
        self.assertFalse((self.laptop_state / "last-copy.json").exists())
        self.assertIn("no host is set", self.laptop("host", "clear", ok=False))


class PortableRepositoryTests(TwoMachines):
    def setUp(self):
        super().setUp()
        self.join()
        self.mine = checkout(self.laptop_home / "code/garden", "https://user:s3cret@github.com/example/garden.git")
        self.theirs = checkout(self.host_home / "Projects/garden", REMOTE)

    def add_ready(self, path):
        return self.laptop("add", "Work", "--repo", str(path), "--done-when", "Done", "--ready")

    def test_a_folder_here_becomes_the_checkout_on_the_host(self):
        self.host("checkouts", "add", str(self.host_home / "Projects"))
        item = self.add_ready(self.mine)
        self.assertEqual((item["repo"], item["repo_identity"], item["status"]),
                         (str(self.theirs), "github.com/example/garden", "ready"))
        for path in self.root.rglob("*"):
            if path.is_file() and "state" in path.parts:
                self.assertNotIn(b"s3cret", path.read_bytes(), path)

    def test_a_repository_already_used_by_an_item_needs_no_registration(self):
        self.host("add", "Earlier", "--repo", str(self.theirs))
        self.assertEqual(self.add_ready(self.mine)["repo"], str(self.theirs))

    def test_a_worktree_here_finds_the_main_checkout_there(self):
        self.host("checkouts", "add", str(self.theirs))
        for repo in (self.mine, self.theirs):
            git(repo, "commit", "-q", "--allow-empty", "-m", "start")
            git(repo, "worktree", "add", "-q", str(repo.with_name("garden-tree")))
        self.host("checkouts", "add", str(self.theirs.parent))
        self.assertEqual(self.add_ready(self.mine.with_name("garden-tree"))["repo"], str(self.theirs))

    def test_unknown_repositories_become_an_idea_without_a_repo_and_say_so(self):
        plain = self.laptop_home / "plain"
        plain.mkdir()
        inside = self.mine / "inside"
        inside.mkdir()
        for path, reason in ((self.mine, "no checkout of github.com/example/garden"), (plain, "no Git remote"),
                             (inside, "no Git remote"), ("/nowhere/at/all", "not a folder on either machine")):
            item = self.add_ready(path)
            self.assertEqual((item["repo"], item["status"]), (None, "idea"))
            self.assertIn(reason, item["repo_note"])
            self.assertIn("saved without a repo", self.said)
        self.assertIn("no checkout of", self.laptop("edit", item["id"], "--repo", str(self.mine), ok=False))
        self.assertIn("repo_note", self.host("show", item["id"]))
        self.host("checkouts", "add", str(self.theirs))
        self.laptop("edit", item["id"], "--repo", str(self.mine), "--status", "ready")
        self.assertNotIn("repo_note", self.host("show", item["id"]))

    def test_several_checkouts_are_not_guessed_until_one_is_chosen(self):
        second = checkout(self.host_home / "Projects/garden copy", REMOTE)
        self.host("checkouts", "add", str(self.theirs.parent))
        item = self.add_ready(self.mine)
        self.assertIsNone(item["repo"])
        self.assertIn("several checkouts", item["repo_note"])
        self.host("checkouts", "add", str(second))
        self.assertEqual(self.add_ready(self.mine)["repo"], str(second))
        self.host("checkouts", "remove", str(second))
        self.assertIsNone(self.add_ready(self.mine)["repo"])

    def test_an_import_asks_git_about_a_repository_once(self):
        wanted = {"path": "/there", "found": True, "identity": "github.com/example/garden"}
        items = [{"id": str(number), "title": "Item", "status": "idea", "created": "2026", "repo": wanted} for number in range(20)]
        with Store(self.host_state) as store:
            checkouts.register(store, self.theirs)
            with mock.patch.object(repos, "_git", wraps=repos._git) as asked:
                report = importer.receive(store, items, False)
        self.assertEqual([line for line in report["new"] if "repo_note" in line], [])
        self.assertLess(asked.call_count, 10)

    def test_a_path_that_only_exists_on_the_host_is_used_as_it_is(self):
        # Both temporary machines share one disk, so ask the host's part directly.
        with Store(self.host_state) as store:
            found = checkouts.resolve(store, {"path": str(self.theirs), "found": False, "identity": None})
        self.assertEqual(found, (str(self.theirs), "github.com/example/garden", None))

    def test_only_checkouts_can_be_registered(self):
        self.assertIn("not a main Git checkout", self.host("checkouts", "add", str(self.host_home), ok=False))
        self.assertIn("not registered", self.host("checkouts", "remove", str(self.host_home), ok=False))


class ImportTests(TwoMachines):
    def setUp(self):
        super().setUp()
        self.theirs = checkout(self.host_home / "Projects/garden", REMOTE)
        self.host("checkouts", "add", str(self.theirs))
        self.mine = checkout(self.laptop_home / "code/garden", REMOTE)
        self.unknown = checkout(self.laptop_home / "code/pond", "git@github.com:example/pond.git")
        ready = ["--done-when", "Done", "--ready"]
        self.finished = self.laptop("add", "Finished", "--repo", str(self.mine), *ready)
        run = self.laptop("claim", self.finished["id"], "--owner", "laptop")["run_id"]
        self.laptop("checkpoint", self.finished["id"], "--run", run, "--status", "review", "--file",
                    self.checkpoint_file(summary="Ready to look at"))
        self.waiting = self.laptop("add", "Waiting", "--repo", str(self.mine), *ready)
        self.elsewhere = self.laptop("add", "Pond", "--repo", str(self.unknown), *ready)
        self.active = self.laptop("add", "Active", "--repo", str(self.unknown), *ready)
        self.laptop("claim", self.active["id"], "--owner", "laptop")
        self.host("add", "waiting")
        self.before = self.laptop("show", self.finished["id"])
        self.join()

    def test_the_plan_changes_nothing_and_the_import_can_be_repeated(self):
        host_before = self.host("list")
        plan = self.laptop("import")
        self.assertFalse(plan["applied"])
        self.assertEqual({line["id"] for line in plan["new"]}, {self.finished["id"], self.waiting["id"], self.elsewhere["id"]})
        self.assertIn("work is running", plan["skipped"][0]["reason"])
        self.assertEqual([line["title"] for line in plan["new"] if "same_title_as" in line], ["Waiting"])
        self.assertEqual(self.host("list"), host_before)
        self.assertEqual(list(self.root.rglob("backups")), [])

        done = self.laptop("import", "--apply")
        self.assertTrue(os.path.exists(done["backup"]) and os.path.exists(done["own_backup"]))
        self.assertEqual(done["new"], plan["new"])
        after = self.host("list")
        self.assertEqual(len(after), 4)
        there = self.host("show", self.finished["id"])
        self.assertEqual(there["repo"], str(self.theirs))
        for name in ("title", "status", "result", "created", "updated", "run_id", "runs"):
            self.assertEqual(there[name], self.before[name], name)
        self.assertEqual(without(there["history"], "sequence")[:-1], without(self.before["history"], "sequence"))
        self.assertEqual(there["history"][-1]["event"], "imported")
        pond = self.host("show", self.elsewhere["id"])
        self.assertEqual((pond["repo"], pond["status"], pond["repo_identity"]), (None, "idea", "github.com/example/pond"))

        self.host("edit", self.waiting["id"], "--title", "Changed on the host")
        after = self.host("list")
        again = self.laptop("import", "--apply")
        self.assertEqual((again["new"], again["backup"], len(again["already_there"])), ([], None, 3))
        self.assertEqual(self.host("list"), after)

    def test_a_lost_reply_does_not_import_twice(self):
        self.network("lost-reply:1", "ok")
        self.assertIn("Run the import again", self.laptop("import", "--apply", ok=False))
        self.assertEqual(self.laptop("import", "--apply")["new"], [])
        self.assertEqual(len(self.host("list")), 4)

    def test_going_back_shows_the_own_backlog_unchanged(self):
        self.laptop("import", "--apply")
        self.laptop("host", "clear")
        self.assertEqual(self.laptop("show", self.finished["id"]), self.before)
        self.assertEqual(len(self.laptop("list")), 4)


class GuardTests(TwoMachines):
    def test_the_real_home_is_refused(self):
        real = pwd.getpwuid(os.getuid()).pw_dir
        with self.assertRaises(AssertionError):
            run_cli(dict(self.laptop_env, HOME=real), "host")
        self.assertEqual(self.tailscale.connections, 0)


if __name__ == "__main__":
    unittest.main()
