#!/usr/bin/env python3
"""Private idea backlog, task claims, checkpoints, and review reports. Stdlib only."""
import sqlite3
import sys

from tracker.cli import main

if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, sqlite3.Error) as error:
        print("furnace: " + str(error), file=sys.stderr)
        sys.exit(1)
