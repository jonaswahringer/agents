"""Messages between two machines: JSON over HTTP, always at one path.

GET returns the greeting, POST carries one request. The other machine sends nothing
before it has checked the greeting, so a failed connection or a version mismatch
can't change anything.
"""
import json

VERSION = 1
PATH = "/furnace"
CONTENT_TYPE = "application/json"
MAX_BODY = 64 * 1024 * 1024


def greeting():
    return {"furnace": "serve", "protocol": VERSION}


def is_greeting(message):
    return isinstance(message, dict) and message.get("furnace") == "serve"


def encode(message):
    return json.dumps(message, ensure_ascii=True).encode("ascii")


def decode(body):
    """Return the message, or None for a cut-off body or something else."""
    try:
        return json.loads(body)
    except ValueError:
        return None
