"""One SSH connection to the machine that keeps the backlog."""
import re
import shlex
import subprocess
import tempfile
import threading

from . import protocol

DEFAULT_COMMAND = "~/.local/bin/furnace"
HOST_NAME = re.compile(r"(?:[A-Za-z0-9_][A-Za-z0-9._-]*@)?[A-Za-z0-9][A-Za-z0-9._-]*")
OPTIONS = ("-T", "-a", "-x", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=5",
           "-o", "ServerAliveCountMax=2", "-o", "ClearAllForwardings=yes")
PATIENCE = 30


class Unreachable(Exception):
    """The host did not answer, and nothing was sent to it."""


class LostReply(Exception):
    """A request was sent, but its answer never came. The host may have carried it out."""


class HostProblem(ValueError):
    """The host answered, but furnace there can't be used."""


def check_host(name):
    if not HOST_NAME.fullmatch(name):
        raise ValueError("host must be a plain SSH name such as mini or me@mini; put ports and keys in ~/.ssh/config")
    return name


def remote_command(command):
    """The only text a shell on the host sees. Titles, paths and texts travel as data on stdin."""
    if command.startswith("~/"):
        return '"$HOME"/' + shlex.quote(command[2:]) + " serve"
    return shlex.quote(command) + " serve"


class Connection:
    def __init__(self, host, command=DEFAULT_COMMAND):
        self.host, self.command = check_host(host), command
        self.errors = tempfile.TemporaryFile()
        try:
            self.process = subprocess.Popen(["ssh", *OPTIONS, "--", host, remote_command(command)], stdin=subprocess.PIPE,
                                            stdout=subprocess.PIPE, stderr=self.errors)
        except OSError as error:
            self.errors.close()
            raise Unreachable("ssh could not start: " + str(error))
        try:
            self._greet()
        except BaseException:
            self.close()
            raise

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.close()

    def _readline(self):
        watchdog = threading.Timer(PATIENCE, self.process.kill)
        watchdog.start()
        try:
            return self.process.stdout.readline(protocol.MAX_LINE)
        finally:
            watchdog.cancel()

    def _greet(self):
        # Shell start files on the host may print something first.
        for _ in range(200):
            line = self._readline()
            if not line:
                break
            message = protocol.decode(line)
            if protocol.is_greeting(message):
                return self._check_version(message.get("protocol"))
        self._explain_silence()

    def _check_version(self, theirs):
        if theirs != protocol.VERSION:
            older = "this machine" if isinstance(theirs, int) and theirs > protocol.VERSION else self.host
            raise HostProblem("furnace versions differ: this machine speaks protocol " + str(protocol.VERSION) + ", "
                              + self.host + " speaks " + str(theirs) + ". Run `agents update` on " + older + ".")

    def _explain_silence(self):
        self.process.stdin.close()
        try:
            code = self.process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            self.process.kill()
            code = self.process.wait()
        self.errors.seek(0)
        said = self.errors.read().decode("utf-8", "replace").strip()
        last = said.split("\n")[-1] if said else ""
        if code == 255 or code < 0:
            raise Unreachable(last or "no answer within " + str(PATIENCE) + " seconds")
        if code in (126, 127):
            raise HostProblem("furnace was not found on " + self.host + " at " + self.command
                              + ". Install it there, or name its place with: furnace host set " + self.host + " --command PATH")
        if "invalid choice" in said and "serve" in said:
            raise HostProblem("furnace on " + self.host + " is too old to share its backlog. Run `agents update` there.")
        raise HostProblem("furnace on " + self.host + " did not start: " + (last or "exit code " + str(code)))

    def request(self, operation, **fields):
        try:
            self.process.stdin.write(protocol.encode({"operation": operation, "fields": fields}))
            self.process.stdin.flush()
        except OSError:
            raise LostReply()
        reply = protocol.decode(self._readline())
        if not isinstance(reply, dict) or "ok" not in reply:
            raise LostReply()
        if not reply["ok"]:
            raise ValueError(reply["error"])
        return reply["result"]

    def close(self):
        try:
            self.process.stdin.close()
        except OSError:
            pass
        try:
            self.process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            self.process.kill()
            self.process.wait()
        self.process.stdout.close()
        self.errors.close()
