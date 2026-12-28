"""Command line: parse arguments, call the backlog, print the result."""
import argparse
import json
import os
from pathlib import Path
import sys

from . import checkouts, keeper, report, server
from .private import default_state
from .store import EDIT_STATUSES, EDITABLE, STATUSES

DESCRIPTION = "Private idea backlog, task claims, checkpoints, and review reports. Stdlib only."


def build_parser():
    parser = argparse.ArgumentParser(description=DESCRIPTION)
    parser.add_argument("--state-dir", type=Path, default=default_state())
    sub = parser.add_subparsers(dest="action", required=True)
    for action in ("add", "edit"):
        p = sub.add_parser(action)
        p.add_argument("title" if action == "add" else "id")
        if action == "edit":
            p.add_argument("--title")
            p.add_argument("--status", choices=EDIT_STATUSES)
        else:
            p.add_argument("--ready", action="store_true")
        p.add_argument("--repo")
        p.add_argument("--brief", default="" if action == "add" else None)
        p.add_argument("--done-when", default="" if action == "add" else None)
        p.add_argument("--priority", type=int, default=0 if action == "add" else None)
    sub.add_parser("list")
    sub.add_parser("report")
    p = sub.add_parser("show")
    p.add_argument("id")
    p = sub.add_parser("claim")
    p.add_argument("id", nargs="?")
    p.add_argument("--owner", required=True)
    p = sub.add_parser("checkpoint")
    p.add_argument("id")
    p.add_argument("--run", required=True)
    p.add_argument("--status", choices=STATUSES, required=True)
    p.add_argument("--file", type=Path, required=True, help="private JSON object containing result and optional exact-session fields")
    p = sub.add_parser("clear-resume")
    p.add_argument("id")
    p.add_argument("--run", required=True)
    p.add_argument("--reviewed", action="store_true")
    p = sub.add_parser("host", help="use the backlog of another machine")
    choice = p.add_subparsers(dest="choice")
    q = choice.add_parser("set", help="use the backlog on this host")
    q.add_argument("address", help="for example https://mini.example.ts.net:8776")
    choice.add_parser("clear", help="go back to this machine's own backlog")
    p = sub.add_parser("sync", help="send ideas saved offline")
    p.add_argument("--discard", metavar="ID", help="delete one unsent idea instead")
    p = sub.add_parser("import", help="move this machine's own backlog to the host; shows the plan first")
    p.add_argument("--apply", action="store_true", help="do it, after a backup on both machines")
    p = sub.add_parser("checkouts", help="on the host: folders where other machines' repositories are looked up")
    choice = p.add_subparsers(dest="choice")
    for name in ("add", "remove"):
        choice.add_parser(name).add_argument("path")
    p = sub.add_parser("serve", help="on the host: answer other machines through Tailscale Serve")
    p.add_argument("--allow", metavar="LOGIN", action="append", required=True, help="Tailscale login that may use this backlog; repeatable")
    p.add_argument("--port", type=int, default=server.DEFAULT_PORT, help="loopback port, by default %(default)s")
    return parser


def say(text):
    print("furnace: " + text, file=sys.stderr)


def run(args, backlog):
    """A command on the backlog, wherever it is kept."""
    if args.action == "add":
        return backlog.add(args.title, args.repo, brief=args.brief, done_when=args.done_when, priority=args.priority,
                           ready=args.ready)
    if args.action == "edit":
        return backlog.edit(args.id, {name: getattr(args, name) for name in EDITABLE})
    if args.action == "claim":
        return backlog.claim(args.owner, args.id)
    if args.action == "checkpoint":
        return backlog.checkpoint(args.id, args.run, args.status, json.loads(args.file.read_text()))
    if args.action == "clear-resume":
        return backlog.clear_resume(args.id, args.run, args.reviewed)
    if args.action == "list":
        return backlog.items()
    if args.action == "report":
        snapshot = backlog.snapshot()
        return report.render(snapshot, backlog.source)
    return backlog.show(args.id)


def run_host(args):
    if args.choice == "set":
        return keeper.set_host(args.state_dir, args.address, say)
    return keeper.clear_host(args.state_dir, say) if args.choice == "clear" else keeper.show_host(args.state_dir)


def run_for_client(args):
    """Commands that only make sense while another machine keeps the backlog."""
    with keeper.open_client(args.state_dir, say) as backlog:
        if args.action == "import":
            return backlog.import_own(args.apply)
        return backlog.discard(args.discard) if args.discard else backlog.sync()


def run_on_host(args):
    """Commands that only make sense where the backlog is kept."""
    with keeper.open_own_store(args.state_dir) as store:
        if args.choice == "add":
            return checkouts.register(store, args.path)
        return checkouts.unregister(store, args.path) if args.choice == "remove" else checkouts.known(store)


def run_server(args):
    # Opened once now, so a machine that can't be the host says so at the start.
    keeper.open_own_store(args.state_dir).close()
    server.serve(args.port, args.allow, server.own_key(args.state_dir), lambda: keeper.open_own_store(args.state_dir))


SPECIAL = {"host": run_host, "sync": run_for_client, "import": run_for_client, "checkouts": run_on_host, "serve": run_server}


def main(argv=None):
    os.umask(0o077)
    args = build_parser().parse_args(argv)
    if args.action in SPECIAL:
        result = SPECIAL[args.action](args)
    else:
        with keeper.open_backlog(args.state_dir, say) as backlog:
            result = run(args, backlog)
    if result is not None:
        print(result if isinstance(result, str) else json.dumps(result, ensure_ascii=False, indent=2))
    return 0
