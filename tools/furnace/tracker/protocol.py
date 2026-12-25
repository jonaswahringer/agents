"""Messages between two machines: one JSON object per line, over any pair of streams.

The host greets first. The other machine sends nothing before it has checked the
greeting, so a failed connection or a version mismatch can't change anything.
"""
import json

VERSION = 1
MAX_LINE = 64 * 1024 * 1024


def greeting():
    return {"furnace": "serve", "protocol": VERSION}


def is_greeting(message):
    return isinstance(message, dict) and message.get("furnace") == "serve"


def encode(message):
    # ASCII only: the host's shell may run without a UTF-8 locale.
    return (json.dumps(message, ensure_ascii=True) + "\n").encode("ascii")


def decode(line):
    """Return the message, or None for a cut-off line or other output."""
    if not line.endswith(b"\n"):
        return None
    try:
        return json.loads(line)
    except ValueError:
        return None
