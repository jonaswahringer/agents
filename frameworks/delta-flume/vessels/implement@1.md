---
outputs:
  pull_request: needs_decision
  report: not_needed
---

# Implement vessel

## Purpose

Turn an agreed change into working code that fits the project as if it had always been there.

## Policy

### Unit

One agreed change, such as a feature or an improvement, in one PR that a human can review in one sitting.

- **Key:** `implement/<project>/<instance>/<subject>`, for example `implement/tiro/features/offline-notes`. The subject names the change, so a later wish for it reaches the same agent.
- **Message:** what people can do afterwards that they cannot do now, what was decided already, and what does not belong to it. A link to the prototype or report it comes from, if there is one.

### Priority

What does it cost if this waits? The trigger decides by this table:

| Priority | If it waits | Here, for example |
|---|---|---|
| critical | it costs more every hour | rare: a change that stops an ongoing loss |
| high | it costs something within days, or someone is stuck | other agreed work cannot start without it |
| normal | someone wants it, but it can wait | a feature a human asked for |
| low | nobody would notice for a month | an improvement that only the code feels |

### Work

- **Build what was agreed,** and nothing beside it. Name other ideas in the PR.
- **It has to fit.** Find where the change belongs and use what is there. When it only goes in by bolting it on, stop and ask: say what is in the way, and which refactor you recommend.
- **Ask about what only a human can decide,** such as what people see, a new dependency, or what happens to existing data. Put your recommendation first. Decide the rest yourself, and name it in the PR.
- **Too big for one review?** Ask before you build, with the parts you would split it into and their order.
- **A refactor that has to come first** is a commit of its own.

### Verify

Cheapest first:

1. The project's compiler, linter, tests and CI (d). New behaviour comes with a test that fails without it.
2. The runtime check the project names, such as a smoke test in its AGENTS.md (d). If it names none, the PR says so.
3. A review agent, which delta-flume starts, compares the PR with the message: is everything there, is anything there that nobody agreed to, and does it fit the project (s)?

### Output

- **A PR**, which a human merges or closes. Its description says what people can do now, shown as before and after, the decisions you made, which checks ran, failed or were skipped, and what nobody has tried yet, such as on a real device.
- **A report**, only when the reasoning is too long for the PR. The PR links to it, and nobody has to decide on it.
