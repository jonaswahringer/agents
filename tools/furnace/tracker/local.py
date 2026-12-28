"""The backlog when this machine keeps it itself."""
from . import repos


class LocalBacklog:
    source = "Recorded on this machine."

    def __init__(self, store):
        self.store = store
        self.items, self.show, self.snapshot = store.items, store.show, store.snapshot
        self.claim, self.checkpoint, self.clear_resume = store.claim, store.checkpoint, store.clear_resume

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.store.close()

    def _repo(self, path):
        return repos.on_this_machine(path, self.store.state) if path else None

    def add(self, title, repo=None, **fields):
        return self.store.add(title, self._repo(repo), **fields)

    def take_in(self, idea):
        """Add an idea that was meant for a host. Its repository is a folder on this machine or unknown."""
        wanted, repo = idea["repo"], None
        if wanted:
            try:
                repo = self._repo(wanted["path"])
            except (OSError, ValueError) as error:
                repo = repos.Repo(identity=wanted["identity"], note=str(error))
        return self.store.add(idea["title"], repo, idea["brief"], idea["done_when"], idea["priority"],
                              idea["ready"] and not (repo and repo.note), key=idea["id"], created=idea["created"])

    def edit(self, key, changes):
        changes = {name: value for name, value in changes.items() if value is not None}
        if "repo" in changes:
            changes["repo"] = repos.on_this_machine(changes["repo"], self.store.state)
        return self.store.edit(key, changes)
