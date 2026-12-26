"""One HTTPS connection to the machine that keeps the backlog. It lasts for one command."""
import http.client
from urllib.parse import urlsplit

from . import protocol

LOOPBACK = ("127.0.0.1", "localhost", "::1")
CONNECT_PATIENCE = 5
PATIENCE = 30


class Unreachable(Exception):
    """The host did not answer, and nothing was sent to it."""


class LostReply(Exception):
    """A request was sent, but its answer never came. The host may have carried it out."""


class HostProblem(ValueError):
    """The host answered, but furnace there can't be used."""


def check_address(address):
    """Return the address as scheme, host and port only."""
    try:
        parts = urlsplit(address)
        port = parts.port
    except ValueError:
        parts = port = None
    if (not parts or not parts.hostname or parts.path not in ("", "/") or parts.query or parts.fragment or "@" in parts.netloc
            or any(sign <= " " for sign in address)
            or not (parts.scheme == "https" or (parts.scheme == "http" and parts.hostname in LOOPBACK))):
        raise ValueError("host must be an address such as https://mini.example.ts.net:8776")
    return parts.scheme + "://" + parts.netloc.lower()


def host_name(address):
    return urlsplit(address).hostname


class Connection:
    def __init__(self, address):
        parts = urlsplit(check_address(address))
        self.address, self.host = address, parts.hostname
        kind = http.client.HTTPSConnection if parts.scheme == "https" else http.client.HTTPConnection
        self.http = kind(parts.hostname, parts.port, timeout=CONNECT_PATIENCE)
        try:
            self._greet()
        except BaseException:
            self.close()
            raise

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.close()

    def close(self):
        self.http.close()

    def _exchange(self, method, body=None):
        self.http.request(method, protocol.PATH, body, {"Content-Type": protocol.CONTENT_TYPE} if body else {})
        response = self.http.getresponse()
        return response.status, protocol.decode(response.read())

    def _greet(self):
        try:
            self.http.connect()
            self.http.sock.settimeout(PATIENCE)
            status, message = self._exchange("GET")
        except (OSError, http.client.HTTPException) as error:
            raise Unreachable(str(error) or type(error).__name__)
        if status in (502, 503, 504):
            raise Unreachable("the Furnace server there is not running")
        if status == 200 and protocol.is_greeting(message):
            return self._check_version(message.get("protocol"))
        if isinstance(message, dict) and message.get("error"):
            raise HostProblem(self.host + " refused: " + str(message["error"]))
        raise HostProblem("no Furnace server answers at " + self.address + " (HTTP " + str(status) + ")")

    def _check_version(self, theirs):
        if theirs != protocol.VERSION:
            older = "this machine" if isinstance(theirs, int) and theirs > protocol.VERSION else self.host
            raise HostProblem("furnace versions differ: this machine speaks protocol " + str(protocol.VERSION) + ", "
                              + self.host + " speaks " + str(theirs) + ". Run `agents update` on " + older
                              + ("." if older == "this machine" else " and restart its Furnace server."))

    def request(self, operation, **fields):
        body = protocol.encode({"operation": operation, "fields": fields})
        if len(body) > protocol.MAX_BODY:
            raise ValueError("this is too large to send to " + self.host)
        try:
            _, reply = self._exchange("POST", body)
        except (OSError, http.client.HTTPException):
            raise LostReply()
        if not isinstance(reply, dict) or "ok" not in reply:
            raise LostReply()
        if not reply["ok"]:
            raise ValueError(reply["error"])
        return reply["result"]
