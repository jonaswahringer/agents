"""Decide who keeps the backlog: this machine, or a host on the network."""
from . import importer
from .client_files import ClientFiles
from .connection import Connection, Unreachable, check_address
from .local import LocalBacklog
from .remote import RemoteBacklog
from .store import Store


def open_backlog(state, say):
    files = ClientFiles(state)
    return RemoteBacklog(files, say) if files.host() else LocalBacklog(Store(state))


def open_client(state, say):
    files = ClientFiles(state)
    if not files.host():
        raise ValueError("no host is set; this machine keeps its own backlog. See: furnace host set --help")
    return RemoteBacklog(files, say)


def require_own_backlog(state):
    settings = ClientFiles(state).host()
    if settings:
        raise ValueError("this machine uses the backlog on " + settings["host"] + "; run this command there")


def open_own_store(state):
    require_own_backlog(state)
    return Store(state)


def show_host(state):
    files = ClientFiles(state)
    settings = files.host()
    if not settings:
        return {"host": None, "note": "this machine keeps its own backlog"}
    copy = files.last_copy(settings["host"])
    return dict(settings, waiting=len(files.inbox()), last_copy=copy["taken"] if copy else None)


def set_host(state, address, say):
    """Use the backlog on another machine. Saved only after that machine has answered."""
    files, address = ClientFiles(state), check_address(address)
    try:
        Connection(address).close()
    except Unreachable as error:
        raise ValueError(address + " can't be reached, so nothing was changed: " + str(error))
    files.set_host(address)
    own = importer.has_own(state)
    if own:
        say("this machine has " + str(own) + " items of its own, now hidden. `furnace import` shows what would move to " + address)
    return RemoteBacklog(files, say).sync()


def clear_host(state, say):
    """Go back to this machine's own backlog. Ideas that were not sent move into it."""
    files = ClientFiles(state)
    if not files.host():
        raise ValueError("no host is set")
    moved = []
    with Store(state) as store:
        backlog = LocalBacklog(store)
        for idea in files.inbox():
            moved.append(backlog.take_in(idea)["id"])
            files.forget(idea)
    files.clear_host()
    if moved:
        say(str(len(moved)) + " unsent ideas are now in this machine's own backlog")
    return dict(show_host(state), moved=moved)
