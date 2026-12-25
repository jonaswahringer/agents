"""Stands in for ssh in tests: runs the command in a shell with the other machine's home.

Like the real one it joins its arguments and hands them to a shell, so quoting mistakes show.
FAKE_SSH names a folder with `host-home`, `calls.jsonl`, and `mode`, a list of failures used
one per connection: offline, denied, lost-reply, lost-request, noisy, protocol-99.
"""
import json
import os
from pathlib import Path
import subprocess
import sys

folder = Path(os.environ["FAKE_SSH"])
argv = sys.argv[1:]
words = argv[argv.index("--") + 1:]
with open(folder / "calls.jsonl", "a") as calls:
    calls.write(json.dumps(argv) + "\n")
modes = json.loads((folder / "mode").read_text())
mode = modes[0]
if len(modes) > 1:
    (folder / "mode").write_text(json.dumps(modes[1:]))
if mode == "offline":
    print("ssh: connect to host mini port 22: Operation timed out", file=sys.stderr)
    sys.exit(255)
if mode == "denied":
    print("me@mini: Permission denied (publickey).", file=sys.stderr)
    sys.exit(255)
home = str(folder / "host-home")
env = {k: v for k, v in os.environ.items() if k not in ("FAKE_SSH", "XDG_STATE_HOME", "LANG", "LC_ALL")}
env.update(HOME=home, XDG_STATE_HOME=home + "/.local/state")
if mode == "noisy":
    print("Welcome to mini\n{\"not\": \"a greeting\"}", flush=True)
host = subprocess.Popen(["/bin/sh", "-c", " ".join(words[1:])], env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
out = sys.stdout.buffer
greeting = host.stdout.readline()
if not greeting:
    sys.exit(host.wait())
if mode == "protocol-99":
    greeting = greeting.replace(b'"protocol": 1', b'"protocol": 99')
out.write(greeting)
out.flush()
lose = mode.split(":")
for number, line in enumerate(iter(sys.stdin.buffer.readline, b""), 1):
    if lose[0] == "lost-request":
        # The connection breaks in the middle of the request.
        host.stdin.write(line[:-5])
        host.stdin.close()
        host.wait()
        sys.exit(255)
    host.stdin.write(line)
    host.stdin.flush()
    reply = host.stdout.readline()
    if not reply:
        sys.exit(host.wait())
    if lose[0] == "lost-reply" and number == int(lose[1]):
        host.stdin.close()
        host.wait()
        sys.exit(255)
    out.write(reply)
    out.flush()
host.stdin.close()
sys.exit(host.wait())
