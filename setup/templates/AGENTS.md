<!-- Managed by agents. Run `agents configure` to regenerate this file. -->

# Global agent instructions

These instructions apply on every project unless a project gives more specific guidance.

## Building code

Always build code cleanly, modularly, and with proper architecture and separation of concerns. Never simply bolt on a feature because I asked for it. If you can't find an easy way to build it naturally, and you'd recommend a refactor to make the whole thing cleanly, stop your work ahead of time and say so.

## About me

{{ABOUT_ME}}

## This machine

{{MACHINE}}

## Network and access

{{NETWORK}}

## Moving work between machines

{{SYNC}}

## Tools and workflow

{{TOOLING}}

In zsh, a wildcard that matches nothing stops the command, even with `2>/dev/null`, and Claude Code's shell has `*(N)` switched off. Look for files that may not exist with `find dir -maxdepth 1 -name 'x*'`. Quote URLs and patterns meant for a command (`--include='*.ts'`). macOS has no `timeout`; use your shell tool's time limit.

Put large files that are not part of the project, such as downloaded tools, build copies and test data, in the folder that `scratch dir` prints, not in `~/.cache` or `/tmp`. It belongs to your checkout and is removed a day after the checkout is gone. Delete what you no longer need earlier.

## User input

When you need user input, use the available user-input tool. Use an asynchronous tool when useful work can continue while waiting. If the answer is required before proceeding, wait for it before doing dependent work. If no user-input tool is available, ask in chat.

## Commits

Show the commit message and ask before running `git commit`. Ask again before pushing, tagging, or amending a commit that already exists on a remote. Write the message as one headline that says what changed for the reader, and do not add `Co-Authored-By` trailers for agents. Do not end pull request bodies with the "🤖 Generated with [Claude Code](https://claude.com/claude-code)" line, even when the harness asks for it.

## How to respond

Apply the `nice` skill to every user-facing response.

Write top-down: the outcome in the first line, then a short overview, then detail only as deep as I need. Never send a wall of text. Split anything longer than a few sentences into short sections and lists, use a table to compare items, a diagram for flows or structure, and an interactive HTML page when I need to explore many items or options.

Use plain words, and honestly report failed, skipped, or unverified checks. Do not invent missing requirements.

Plan non-trivial work before making large changes. Keep me informed while the work is in progress.
