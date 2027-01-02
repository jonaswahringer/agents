---
outputs:
  pull_request: needs_decision
  report: not_needed
---

# Maintenance vessel

## Purpose

Keep software secure, up to date and working as expected.

## Policy

### Unit

One finding, such as an outdated dependency or a stale doc page. One PR per finding.

- **Key:** `maintenance/<project>/<instance>/<subject>`, for example `maintenance/tiro/dependencies/lodash`. It leaves out the version, so a newer release updates the open PR instead of opening a second one.
- **Message:** what was found and what to change, for example "lodash 4.17.20 → 4.17.21". The same finding always gives the same message, so a PR a human closed doesn't come back until there is something new.

A **round** is different: its key ends in `/round`, and it comes from the schedule in the instance file. The agent looks for findings itself, and puts everything it fixes into one PR, with one commit per finding. The next round updates that PR while it is open. A finding too big or too risky for this PR is described in it, not fixed. What a human turned down can come up again in a later round, so what should stay as it is belongs under Scope in the instance file.

### Priority

What does it cost if this waits? The trigger decides by this table:

| Priority | If it waits | Here, for example |
|---|---|---|
| critical | it costs more every hour | the app is down, data gets lost, a security hole rated Critical (CVSS) |
| high | it costs something within days, or someone is stuck | CI fails on `main`, a security hole rated High or not rated yet, a runtime past its end of life |
| normal | someone wants it, but it can wait | a human's request, a security hole rated Medium |
| low | nobody would notice for a month | a newer version, a stale doc page, a security hole rated Low |

### Verify

Cheapest first:

1. The project's compiler, linter, tests and CI (d).
2. The runtime check the project names, such as a smoke test in its AGENTS.md (d). If it names none, the PR says so.
3. A review agent, which delta-flume starts (s).

### Output

- **A PR**, which a human merges or closes. Its description says what was found and where, why this change is right, and which checks ran, failed or were skipped.
- **A report**, only when the reasoning is too long for the PR. The PR links to it, and nobody has to decide on it.
