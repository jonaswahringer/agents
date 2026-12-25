"""What a machine without its own backlog keeps: the host's name, unsent ideas and the last copy."""
from . import private


class ClientFiles:
    def __init__(self, state):
        self.state = private.private_folder(state)
        self._host, self._copy, self._inbox = self.state / "host.json", self.state / "last-copy.json", self.state / "inbox"

    def host(self):
        return private.read_json(self._host)

    def set_host(self, name, command):
        private.write_json(self._host, {"host": name, "command": command})

    def clear_host(self):
        self._host.unlink()
        if self._copy.exists():
            self._copy.unlink()

    def inbox(self):
        """Unsent ideas, oldest first."""
        ideas = [private.read_json(path) for path in self._inbox.glob("*.json")] if self._inbox.is_dir() else []
        return sorted((idea for idea in ideas if idea), key=lambda idea: (idea["created"], idea["id"]))

    def keep(self, idea):
        private.write_json(self._inbox / (idea["id"] + ".json"), idea)

    def forget(self, idea):
        # Another furnace process may have sent and removed it already.
        try:
            (self._inbox / (idea["id"] + ".json")).unlink()
        except FileNotFoundError:
            pass

    def save_copy(self, host, items):
        private.write_json(self._copy, {"host": host, "taken": private.now(), "items": items})

    def last_copy(self, host):
        copy = private.read_json(self._copy)
        return copy if copy and copy["host"] == host else None
