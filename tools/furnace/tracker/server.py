"""Host side: a small HTTP server on loopback, published to the tailnet by Tailscale Serve.

Tailscale Serve ends the HTTPS connection and names the caller in LOGIN_HEADER. It removes
that header from incoming requests, so another machine can't choose its own name.

Programs on the host, containers included, can reach loopback without Tailscale Serve and
could send any name. So the address that Tailscale Serve forwards to contains a private key,
and the server answers nothing that comes without it.
"""
import hmac
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import secrets
import socketserver
import sys

from . import private, protocol
from .operations import OPERATIONS, answer

ADDRESS = "127.0.0.1"
DEFAULT_PORT = 3777
LOGIN_HEADER = "Tailscale-User-Login"
KEY_FILE = "server-key"


def own_key(state):
    """The key in the forwarding address. Made once, readable only by this user."""
    path = private.private_folder(state) / KEY_FILE
    if not path.exists():
        private.write_text(path, secrets.token_urlsafe(32))
    key = path.read_text(encoding="ascii").strip()
    if len(key) < 32:
        raise ValueError(str(path) + " is damaged; delete it, start the server again and publish it again")
    return key


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"  # One connection carries all requests of a command.
    timeout = 60
    disable_nagle_algorithm = True

    def do_GET(self):
        if self._admit():
            self._reply(200, protocol.greeting())

    def do_POST(self):
        if not self._admit():
            return
        # A web page can't send this type to another site without asking first, and nothing here says yes.
        if self.headers.get("Content-Type") != protocol.CONTENT_TYPE:
            return self._refuse(415, "requests must be " + protocol.CONTENT_TYPE)
        length = self.headers.get("Content-Length", "")
        if not (length.isascii() and length.isdigit()):
            return self._refuse(411, "requests need a length")
        if int(length) > protocol.MAX_BODY:
            return self._refuse(413, "the request is too large")
        body = self.rfile.read(int(length))
        if len(body) < int(length):
            # The connection broke while sending. Half a request is never carried out.
            self.close_connection = True
            return
        request = protocol.decode(body)
        reply = answer(self.server.open_store, request)
        self._note(request, reply)
        self._reply(200, reply)

    def _admit(self):
        if not hmac.compare_digest(self.path.encode("utf-8", "replace"), self.server.path):
            self._refuse(404, "the request came without the server's key; publish the server again as its README describes")
            return False
        login = self.headers.get(LOGIN_HEADER, "")
        if login.lower() in self.server.allowed:
            return True
        self._refuse(403, login + " is not allowed to use this backlog" if login else
                     "Tailscale did not say who is calling; tagged devices can't use this backlog")
        return False

    def _refuse(self, status, reason):
        # The body may be unread, so this connection can't carry another request.
        self.close_connection = True
        self._reply(status, {"ok": False, "error": reason})

    def _reply(self, status, message):
        body = protocol.encode(message)
        self.send_response(status)
        self.send_header("Content-Type", protocol.CONTENT_TYPE)
        self.send_header("Content-Length", str(len(body)))
        if self.close_connection:
            self.send_header("Connection", "close")
        self.end_headers()
        self.wfile.write(body)

    def _note(self, request, reply):
        """Log who did what, never titles or texts."""
        name = request.get("operation") if isinstance(request, dict) else None
        if name != "snapshot":
            self.log_message("%s %s %s", self.headers[LOGIN_HEADER], name if name in list(OPERATIONS) else "unknown",
                             "ok" if reply["ok"] else "refused")

    def log_request(self, code="-", size="-"):
        if code != 200:
            self.log_message("%s answered %s", self.command, code)

    def log_message(self, text, *values):
        # repr keeps control characters from a request out of the log.
        print(private.now(), text % tuple(value if isinstance(value, int) else repr(str(value))[1:-1] for value in values),
              file=sys.stderr, flush=True)


class Server(ThreadingHTTPServer):
    def __init__(self, port, allowed, key, open_store):
        self.path = ("/" + key + protocol.PATH).encode("ascii")
        self.allowed, self.open_store = {login.lower() for login in allowed if login}, open_store
        super().__init__((ADDRESS, port), Handler)

    def server_bind(self):
        # HTTPServer.server_bind also looks up a name for the address. Nothing here needs it,
        # and on some Macs the answer takes 35 seconds.
        socketserver.TCPServer.server_bind(self)
        self.server_name, self.server_port = self.server_address[:2]

    def handle_error(self, request, client_address):
        error = sys.exc_info()[1]
        if isinstance(error, (ConnectionError, TimeoutError)):
            return  # The other machine went away.
        super().handle_error(request, client_address)


def serve(port, allowed, key, open_store):
    """Answer other machines until stopped. Each request opens the backlog for itself."""
    with Server(port, allowed, key, open_store) as server:
        print("furnace: answering on http://" + ADDRESS + ":" + str(server.server_port), file=sys.stderr, flush=True)
        try:
            server.serve_forever()
        except KeyboardInterrupt:
            pass
