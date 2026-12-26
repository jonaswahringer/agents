"""Stands in for Tailscale Serve in tests: names the caller and forwards to the Furnace server,
putting the path of the published address in front as the real one does.

`modes` holds what happens to the next connections; the last one stays: ok, offline, no-server,
login:NAME (someone else), tagged, elsewhere, protocol-99, lost-request, lost-reply:N.
"""
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import threading

LOGIN = "me@example.com"


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    disable_nagle_algorithm = True

    def setup(self):
        super().setup()
        self.mode, self.changes = self.server.next_mode(), 0

    def _pass_on(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        if self.mode == "offline":
            self.close_connection = True
            return
        if self.mode == "no-server":
            return self._answer(502, b"")
        if self.mode == "elsewhere":
            return self._answer(200, b"<html>Another app</html>")
        headers = {name: value for name, value in self.headers.items() if not name.lower().startswith("tailscale-")}
        if self.mode != "tagged":
            headers["Tailscale-User-Login"] = self.mode[6:] if self.mode.startswith("login:") else LOGIN
        path = "/" + self.server.key + self.path
        there = http.client.HTTPConnection("127.0.0.1", self.server.furnace_port, timeout=30)
        try:
            if self.command == "POST" and self.mode == "lost-request":
                # The connection breaks in the middle of the request.
                there.request("POST", path, body[:-5], headers)
                self.close_connection = True
                return
            there.request(self.command, path, body or None, headers)
            reply = there.getresponse()
            status, answer = reply.status, reply.read()
        finally:
            there.close()
        if self.command == "POST":
            self.changes += 1
            self.server.requests.append(body)
            if self.mode == "lost-reply:" + str(self.changes):
                self.close_connection = True
                return
        elif self.mode == "protocol-99":
            answer = answer.replace(b'"protocol": 1', b'"protocol": 99')
        self._answer(status, answer)

    do_GET = do_POST = _pass_on

    def _answer(self, status, body):
        self.send_response(status)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass


class FakeTailscale(ThreadingHTTPServer):
    def __init__(self):
        super().__init__(("127.0.0.1", 0), Handler)
        self.furnace_port, self.key, self.modes, self.connections, self.requests = None, "", ["ok"], 0, []
        self.lock = threading.Lock()
        self.address = "http://127.0.0.1:" + str(self.server_port)
        threading.Thread(target=self.serve_forever, daemon=True).start()

    def next_mode(self):
        with self.lock:
            self.connections += 1
            return self.modes.pop(0) if len(self.modes) > 1 else self.modes[0]

    def stop(self):
        self.shutdown()
        self.server_close()
