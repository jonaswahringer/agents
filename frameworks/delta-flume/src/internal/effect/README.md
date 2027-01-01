# Experiment: an Effect Workflow runner

**Verdict: it works, but don't keep it.** The part worth having is that code decides "now verify, now review". Effect only adds that finished steps are kept after a crash, and a small file written by the node in Go could do that without a second runtime on every machine.

## What it does

Today one agent is told to write, check and review, and decides itself what it does. Here a program leads it:

```
write ─► verify ─► review ─► hand in ─► done
  ▲        │          │         │
  └────────┴──────────┴─────────┘  something was found, at most 3 rounds, then a human is asked
```

- **Each step is saved** in `steps.db`, in the unit's folder on the node, where its agent can neither read nor write.
- **Write** goes on in the unit's Claude session. **Review** is a new agent that can only read.
- **Verify** runs the project's check in the same kind of sandbox as the agent's commands, because the agent wrote what runs there.
- **Only the program hands in.** The agents don't get the pass that `flume pr`, `flume ask` and `flume done` need.

The order is in [steps/unit.ts](steps/unit.ts), what a step does in [steps/steps.ts](steps/steps.ts), and the node's side in [effect.go](effect.go).

## Compared with the Claude runner

| | Claude runner | Effect runner |
|---|---|---|
| Who decides what comes next | the agent | code |
| Review by a second agent | 0 of 6 live runs, though the vessel's rules ask for it; each agent wrote that it skipped it | in every run |
| Node or machine dies | the session goes on, and the agent works out what is done | the session goes on, and finished steps don't run again |
| Only the agent's program dies | the unit fails, a retry goes on in the session | the same, and all steps run again, because a retry is a new run |
| Hitting a refusal, such as from GitHub | the agent repairs it | goes back to the writer as a finding |
| Time for a tiny unit | 23 to 29 s | 31 to 35 s, 5 of them from waiting before a result is saved |
| Tokens new to Claude, same unit | about 12,000 | about 19,000 |
| Needs on each node | one Go program, 15 MB | also Node.js (108 MB) and 21 packages (134 MB, or 1.1 MB as one file, without the sandbox) |
| Memory for each running unit, besides Claude Code | none | about 170 MB |

Measured on 1 January 2027 on an M-series Mac with Haiku 5.5, on a unit that adds one line to one file: six runs each for the times, and three each for the tokens. Of the six runs looked at for the review, three had a crash in the middle. That is enough to see the shape, not to compare quality.

## What was found out

- **It fits `Runner`, and the server did not change.** `Job` got two facts it lacked: the run's name and the kinds of output. The watcher needs nothing new: the program prints what Claude Code prints, and a check is stopped after 10 minutes.
- **The check has no home yet.** It is a flag of the node, so it is the same for every project there. For real use it belongs in the instance file, and then the server has to change after all.
- **The task is written for an agent that leads itself.** The steps have to take back what it says about handing in.
- **One database per unit, not per node.** Two programs at the same time would each take the whole database for their own.
- **A saved step is only as good as its result.** When the node clears a unit's folder, a step's command can die a moment before the steps program, which then saved "failed" for a step that was only cut off. Each result now waits a second before it is saved. A version in Go would need the same care.
- **Waiting for a human stays with the server.** An answer starts a new run, so Effect's way to wait is not used.
- **`effect/workflow` is marked unstable,** so every version is pinned. The sandbox package is a research preview, and `npm audit` reports its `zod`, which here only reads settings that the node writes.

## If the order is worth having

Build it in Go, inside the node: the same steps, one JSON file per run for their results, and the sandbox question solved once. This folder can serve as the specification, and its crash test fits as it is.

## Try it

It needs Node.js 22.19 or newer.

```
(cd src/internal/effect/steps && npm ci)
go test -v ./src/internal/effect                                        # stand-ins for Claude Code and GitHub
DELTA_FLUME_LIVE=haiku go test -v -run WithClaude ./src/internal/effect   # the real Claude Code, with two crashes
delta-flume node --steps src/internal/effect/steps --check "npm test"
```

The crash test sends one unit through three rounds and kills the node with `kill -9` 16 times: in front of steps, in the middle of agents, and right after results are saved. It is skipped where the packages are missing, which includes CI. A vessel that hands in no pull request still gets one agent, without steps.

Not tried: Linux, a large change, a real project, and two units at the same time with real agents.
