"""Command line: parse arguments, call the backlog, print the result."""
import argparse
import json
import os
from pathlib import Path

from . import report
from .store import STATUSES, Store, default_state

DESCRIPTION = "Private idea backlog, task claims, checkpoints, and review reports. Stdlib only."
EDITABLE = ("title", "repo", "brief", "done_when", "priority", "status")


def build_parser():
    parser = argparse.ArgumentParser(description=DESCRIPTION)
    parser.add_argument("--state-dir", type=Path, default=default_state())
    sub = parser.add_subparsers(dest="action", required=True)
    for action in ("add", "edit"):
        p = sub.add_parser(action)
        p.add_argument("title" if action == "add" else "id")
        if action == "edit":
            p.add_argument("--title")
            p.add_argument("--status", choices=("idea", "ready", "review", "done", "blocked", "dropped"))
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
    return parser


def run(args, backlog):
    """Return what the command prints: text, or a value printed as JSON."""
    if args.action == "add":
        return backlog.add(args.title, args.repo, args.brief, args.done_when, args.priority, args.ready)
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
        return report.render(backlog.snapshot())
    return backlog.show(args.id)


def main(argv=None):
    os.umask(0o077)
    args = build_parser().parse_args(argv)
    with Store(args.state_dir) as backlog:
        result = run(args, backlog)
    print(result if isinstance(result, str) else json.dumps(result, ensure_ascii=False, indent=2))
    return 0
