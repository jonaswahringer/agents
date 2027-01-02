<p align="center">
  <img src="logo/banner.svg" alt="delta-flume" width="560">
</p>

<p align="center">
  A framework for agent work that stays the same while tools change.<br>
  v0 · <a href="https://github.com/jonaswahringer/delta-flume">Standalone repo</a>
</p>

A **delta** fans one stream of triggers out to many vessels; a **flume** carries each unit of work to where it happens. Each responsibility gets a **vessel**: a fixed shape that today's agents and tools fill.

## Big picture

```
Typed trigger ─────────────────────────────────┐
                                               ├─► Vessel ─► Output
Loose trigger ─► Triage ─► Route (human) ─────┘
```

| Part | Job |
|---|---|
| Trigger | Starts work. A **typed** trigger already knows its vessel, such as a schedule, an opened PR or a human's go. Everything else is **loose**, such as an email or an idea. |
| Triage | Sorts loose triggers and proposes a vessel. A human approves the route, which makes the trigger typed. |
| Vessel | One responsibility, such as keeping software up to date. |
| Output | What a vessel produces, such as a PR or a report. |

[diagrams/overview.html](diagrams/overview.html) draws it with every vessel, also the planned ones.

## Inside a vessel

A vessel works on **units**, one piece of work each. Every vessel follows the same blueprint:

```
Trigger ─► Queue ─► Agent: write ⇄ verify ─► Land (human) ─► Output
```

- **The agent works alone until Land.** If only a human can decide something, it asks and waits.
- **Checks come before the human.** The program decides what comes next, and not the agent: after writing come the project's own check and a review by a second agent. What they find goes back to the first one. A PR whose CI fails goes back too, at most twice.
- **A human decides at Land:** accept, such as by merging, ask for changes, or turn it down. An output that needs no decision, such as a research report, skips Land.
- **A watcher stops an agent** that goes silent or takes too long. The unit has failed, and a human can retry it.
- **A unit has a key.** The same message for a key is dropped, and a new one goes to the same agent.

[diagrams/blueprint.html](diagrams/blueprint.html) draws and explains every step.

## What stays and what changes

| Layer | Lasts | Holds |
|---|---|---|
| Purpose | decades | why the vessel exists |
| Policy | years | the rules a unit has to pass |
| Mechanism | months | the agents and tools that do the work today |

Every step is one of three kinds, and only a human's verdict is a decision:

| Kind | Example | Its verdict |
|---|---|---|
| **d** deterministic | compiler, tests, CI | a fact |
| **s** stochastic | an agent | a suggestion |
| **h** human | a reviewer | a decision |

## Vessels

| Vessel | Purpose | Status |
|---|---|---|
| [Prototype](vessels/prototype@1.md) | try an idea out, such as a design or a technique, before it is built | defined |
| [Implement (SWE)](vessels/implement@1.md) | turn an agreed change into working, verified code | defined |
| Testing (SWE) | keep a project's tests up to date and compact, for example snapshot tests, and sharpen the suite over time | planned |
| [Maintenance (SWE)](vessels/maintenance@1.md) | keep software secure, up to date and working | defined |
| [Research](vessels/research@1.md) | answer a question with evidence, in a report | defined |
| [Triage](vessels/triage@1.md) | find the right vessel for an idea that comes in without one | defined |
| Meta | improve the overall process, the architecture, or specific vessels | planned |

To add a vessel type, copy [templates/vessel.md](templates/vessel.md) to `vessels/<type>@1.md`. The number is its version: when the rules change, the type gets a new file, and each instance moves to it when a human says so.

## In a project

A project runs one or more **instances** of a vessel type. Each covers one part of the project, with its own scope, schedule and pause switch.

```
<project>/
  AGENTS.md                how to work here, for every agent
  .delta-flume/vessels/
    README.md              how to work here, only for vessels
    maintenance/
      dependencies.md      what one instance does
      docs.md
    triage/
      ideas.md             one is enough for all of your projects
```

- **Split** a type into instances when a part needs its own scope, schedule or way of working. A new subject alone, such as another dependency, stays in the same instance.
- **Name** an instance after what it keeps, such as `dependencies` or `docs`. The name goes into each unit's key.
- **No overlap:** two instances of a type never claim the same subject, so every unit has one owner. They may share a file when each keeps a different part of it.
- **No secrets** in any of these files, only their names and where each comes from.

To set up vessels in a project, follow [setup.md](setup.md). An agent looks through the project, proposes instances on an HTML page, and asks you in two rounds before it writes anything.

## The program

One program runs the fixed parts, under three names: **`delta`** routes the work, **`flume`** does it, and **`delta-flume`** manages the whole. `dfl` is short for each of them. **So far it takes work in, runs agents on it, and brings you what they made to decide on.** The code is in [src/](src/).

[diagrams/architecture.html](diagrams/architecture.html) draws it, from the big picture down to what runs on which machine.

**On every computer,** install it with one command:

```
curl -fsSL https://raw.githubusercontent.com/jonaswahringer/delta-flume/main/install.sh | sh
```

It puts the program for macOS or Linux into `~/.local/bin`, and checks that the download is not damaged. `delta-flume update` gets the newest version later; restart a server or a node to use it. To build it yourself, you need Go: `go build -o ~/.local/bin/delta-flume ./src/cmd/delta-flume`.

**On the one that is always on,** start the server and connect a browser to your inbox:

```
delta-flume serve --listen 100.64.0.1:7420
delta-flume project add --name tiro --repo git@github.com:me/tiro.git
delta-flume inbox --name iphone
```

The server listens on one address in your private network, such as Tailscale, and refuses an address the internet could reach. Without `--listen`, only its own machine reaches it.

**On every other computer,** connect it, and test the connection whenever you like:

```
delta-flume connect --server http://100.64.0.1:7420
delta-flume check
```

`connect` shows a code to scan and a link. Open one of them in a browser that has your inbox, such as on your phone, and allow the computer if both show the same short code. Nobody gets in with the address alone. Use the address that the server was started with (`--url`, or else `--listen`), because `connect` does not trust a link that leads elsewhere. When something is wrong, `check` says what: the server cannot be found, does not answer or is not running, or this computer has no access any more. It also says when this computer or the server needs an update.

Everyone who uses the server has a **token** of their own, which you can take away without touching the others. `connect` makes one for a computer, and `delta-flume token create` for a script or a node:

| Kind | For | May |
|---|---|---|
| `device` | your own computers | do everything |
| `script` | a scan or a CI job | only hand in work |
| `node` | a machine that runs agents | only fetch work, report on it, and read what the vessels of every project cover |
| `browser` | a browser that you connect to the inbox | what the inbox shows, and let in a computer or another browser |

`delta-flume token list` shows them, and `delta-flume token remove --name macbook` shuts one out.

If you lose every `device` token, move `~/.delta-flume/connection.json` away on the server's machine and start the server again. It makes a new one.

**A machine that runs agents** needs Claude Code 2.1.355 or newer, logged in, and on Linux what its sandbox needs, which is `bubblewrap` and `socat`. Ubuntu 24.04 and newer also have to allow it, with `kernel.apparmor_restrict_unprivileged_userns=0` in a file in `/etc/sysctl.d`. Connect the computer first, and then its node, which has a token of its own:

```
delta-flume token create --name mac-mini --kind node | delta-flume connect --with-token --server http://100.64.0.1:7420
delta-flume node --capacity 2
```

Each unit gets its own checkout and branch there, and its agent goes on in the same session when the unit comes back. Once a unit has landed or is closed, everything of it is removed from the node, also work that was never handed in. When the disk has less than 15 GB free (`--min-free`), units that wait lose their downloads and the folders that the project's `.gitignore` names, such as `node_modules`, longest unused first. Agents know this rule, and are told what is gone when they go on. An agent at work loses nothing. If an agent prints nothing for 20 minutes, or works for 1.5 times the `allowance_minutes` of its instance, the node stops it. The unit has failed then, its work stays, and `flume retry` lets the agent go on.

**What an agent can reach.** It runs in a sandbox of the operating system, and does not start without one:

| Open | Closed |
|---|---|
| its own checkout and temporary folders | your home folder, with every login, other disks, and the data and settings of services such as a database |
| the registries packages come from, such as npm and PyPI | every other website, GitHub included |
| its node, for the commands below | the server, and everything else on your network |

**Only a research agent reads the web.** It can search, and read any public page, because its vessel type says `reads_web: true`. It judges itself how far to trust a page. A page can still try to mislead it, so it has no login within reach, cannot open a page in your own network, and hands in nothing but a report. Its commands are as closed in as any other agent's.

The settings of the project and your own do not count for an agent, because they could open the sandbox. It cannot start a server either, not even a local one, so tests that need one run in CI.

What it can read, it could still send to a package registry, which takes uploads as well. So give a vessel only projects whose code may leave this machine through a mistake of an agent.

**Planned: a virtual machine for each agent.** Today's sandbox is the one built into Claude Code. A VM works the same way for every agent program, on macOS and on Linux, and in a macOS VM an agent can also try out an app in the simulator. This is decided and tried out in [a demo](https://github.com/jonaswahringer/agents/pull/91), but not part of the program yet:

| Part | Choice |
|---|---|
| Linux VM, for most projects | [microsandbox](https://microsandbox.dev), on a Mac, or on Linux with KVM |
| macOS VM, for projects that need Xcode | [Tart](https://github.com/openai/tart), on a Mac |
| The only way out of a VM | a **door** on the node. It passes on what is allowed, adds the login itself, so the agent never holds it, and writes a log. |
| What is allowed | **permission sets**, one small file each, such as `npm`. A project names the ones it needs. |

The demo ran with scripted models. Not tried yet: a real model, two VMs at once, CocoaPods, Swift packages and signing.

**How an agent hands in its work.** It has these commands, and the node carries them out with your logins:

| Command | What happens |
|---|---|
| `flume pr` | the node takes its commits, for a PR |
| `flume report` | its report goes to your report store |
| `flume vessels`, `flume propose` | for triage: see where work can go, and propose a route for you to accept |
| `flume ask` | the unit waits for your answer |
| `flume done` | the agent is finished, and the node goes on |

**The node decides what comes next,** in the same order every time. No agent can leave out a step:

```
write ─► verify ─► review ─► hand in ─► done
  ▲        │          │
  └────────┴──────────┘  something was found
```

| Step | What happens |
|---|---|
| Write | The agent works until it says `flume done`. What it has handed in is held back. |
| Verify | For a PR, the node looks whether everything is committed, and runs the project's check. |
| Review | A second agent reads the work. It knows only the task, and can change nothing. Real problems go back; small remarks go into the PR. |
| Hand in | Exactly the commit that was reviewed is pushed and its PR opened or updated. You hear of reports and routes only now. |

- **The check** is one line in the instance file, such as `check: npm test`. Only the default branch counts, so an agent cannot change it for itself. It runs in the unit's checkout, in a sandbox like the agent's but without any network, and for 10 minutes at most. Tests that start a local server fail there on a Mac, so name a check without them and leave those to CI. Without the line, the review still takes place, and the PR says that no check has run. Update the server and the nodes before you add it: an older server refuses the whole file, and an older node ignores the line.
- **It stops when it gets no further:** the same finding twice in a row, work that comes back unchanged, or the fifth round. Then you get a question with what was found. Your answer starts new rounds, and the next review hears it.
- **After a crash** it goes on at the step that was cut off. The node saves every finished step in `steps.json` in the unit's folder, where no agent can read or write. The same counts for `flume retry`; with a `--note`, the agent writes again first.

- **Only its own:** a node pushes nothing but the unit's branch, and never over someone else's commits. An agent can hand in only what its vessel type lists.
- **CI:** a PR that changes what runs in CI, such as `.github`, is refused unless the instance file says `may_change_ci: true`. The workflows you have still run an agent's code before you see it, so give them no secret that this code may not have.
- **Only green PRs:** you hear of a PR once its CI is through. A failed CI check or a merge conflict goes back to the same agent, at most twice, and then to you with the reason.
- **Logins:** PRs need the GitHub CLI `gh`, logged in, on each node and on the server's machine.
- **Report store:** `delta-flume node --report-command "<command>"` names the program that uploads a report. It does so before the review, because a PR can link to the report. It gets the file's path, and the first address it prints is where the report is. An agent wrote it, so open it as you would a page from a stranger.

A trigger hands in work with one command:

```
delta trigger --key maintenance/tiro/dependencies/lodash \
  --message "lodash 4.17.20 → 4.17.21" --priority low --trigger-name weekly-scan
```

The answer is `queued`, `updated` (a new message for a known key) or `dropped` (nothing new). A project or instance that doesn't exist, or whose file has a mistake, is refused. A newly merged instance is found at once; any other change to one counts within about two minutes. A script without a home folder sets `DELTA_FLUME_SERVER` and `DELTA_FLUME_TOKEN`, or sends the same four fields as JSON to `POST /triggers`.

**A schedule needs no script.** One line in the front matter of an instance file sends its agent on a round:

```
schedule: every sunday at 05:00      # or: every day at …, every month at …
```

The agent then looks for work itself, and the next round updates the PR of the last one while it is open. Until that round is over, you cannot accept the PR in your inbox. The time is the server's local one. A new schedule waits for its first time, a round that was missed while the server was off starts late, and none starts while the last one is still queued, running or asking you something.

**An idea needs no vessel.** Write it into **A new idea** at the top of your inbox. A triage agent compares it with what your vessels cover and proposes where it goes, with which priority and in which words. Nothing starts before you accept that. When no vessel fits, it asks you. For this, one of your projects needs a triage instance, such as `.delta-flume/vessels/triage/ideas.md`. It covers all of them.

**Your inbox** is a web page on the server, at `/inbox/`. It lists what waits for you, each with a short title, and below that the work under way. Open one to read it and decide right there, on a phone or a computer:

| What waits | What you can do |
|---|---|
| a PR or another output | accept it (a PR is merged), turn it down, or ask its agent for changes |
| a proposed route for an idea | accept it, and the vessel gets the work; turn it down; or say what should be different |
| an agent's question | answer, or drop the work |
| a unit that failed | try again, with a hint if you have one, or drop it |
| a new report | open it, and it counts as read |

You always accept exactly the version you saw, and an open page never changes under your finger: it says when there is something new. To connect a browser, open the link that this prints on it, or scan the code. They are the same invite, which works once and for ten minutes:

```
delta-flume inbox --name iphone
```

Once one browser is connected, it can let in others. The new one shows a code, which you enter in the inbox of the connected one. You need this on a phone, for example, where every app keeps a browser of its own.

A script or another website cannot decide for you: the inbox takes only browsers that you connected, and only its own page can send a decision. Whoever holds one of these browsers can decide as you do, and let in a computer that can do everything. An invite with a name that another browser has takes that one's place; a code never does, so one more browser on your iPhone becomes `iphone-browser-2`. Browsers show the inbox's cookie to every other server on the same host name, so run none there that you don't trust. If you lose a phone, `delta-flume token remove --name iphone-browser` shuts it out, and `delta-flume push remove --name iphone` stops its messages.

See the work and what it waits for in the terminal (`--all` adds what is finished), and try failed work again:

```
flume queue
flume retry --key maintenance/tiro/dependencies/lodash --note "the registry is back"
```

**Your phone and computer tell you** when something waits. This works with [Bark](https://bark.day.app), an app for iPhone, iPad and Mac, and needs no other server. You set it up on the device itself, in its inbox: the bell at the top opens **Notifications**. A tap connects Bark, then you copy a key into it and send a test.

| What happened | What you get |
|---|---|
| a PR is ready, an agent asks something, a unit failed | a push with a sound |
| a computer was let in | a push with a sound, so you notice when it was not you |
| a new report | a push without one |
| there was nothing to do | nothing |
| you have decided, answered, retried or read it, on any device | the push turns into "Handled" on all of them, without a sound |
| a PR that waited for you got a new version | the push turns into "Checks run again", without a sound |

Every push goes to all of your devices, and a tap opens the inbox. It goes from your server through Apple, encrypted with a key that only your server and the device have, so Apple cannot read it. If your devices reach the server at another address than `--listen`, such as an `https` one, name it with `delta-flume serve --url`. Tailscale encrypts what goes between your machines. On any other network, use `https`, or others there can read your login along. `delta-flume push list`, `push test` and `push remove` do the rest in a terminal.

**Which work starts first:** the highest priority, then what has waited longest. Every two weeks in the queue count as one step up, at most to high (`--raise-every` changes that). **Where it runs:** on any node that has room and what the instance `needs`. A node has its system, `macos` or `linux`, and what you name when you start it, such as `delta-flume node --has docker`. A unit goes back to the node it was on, unless that one takes no work or has been silent for two minutes. If a node disappears for good, `flume retry` gives its running work to another one.

These are all the statuses a unit can have, and everything that changes one:

```mermaid
stateDiagram-v2
  [*] --> queued: a first message arrives
  queued --> running: a node starts the agent
  running --> in_review: the agent finishes, an output waits for a human
  running --> landed: the agent finishes, no output needs a decision
  running --> input_required: the agent asks a human
  running --> closed: the agent finishes, nothing came of it
  running --> failed: the agent cannot start, is silent or over its limit
  running --> queued: the run ends, a newer message waits
  running --> queued: a human retries, its node is gone
  input_required --> queued: a human answers, or a new message arrives
  input_required --> closed: a human drops it
  in_review --> landed: a human accepts, such as by merging
  in_review --> closed: a human turns it down
  in_review --> queued: a new message arrives
  in_review --> queued: a check fails, and its agent repairs it
  in_review --> queued: a human asks for changes
  failed --> queued: a human retries, or a new message arrives
  failed --> closed: a human drops it
  landed --> queued: a new message arrives
  closed --> queued: a new message arrives
```

## More

| File | What it is |
|---|---|
| [diagrams/why-vessels.html](diagrams/why-vessels.html) | One slide on why vessels beat role-based agents. |
| [diagrams/vs-factory.html](diagrams/vs-factory.html) | One slide comparing delta-flume with a typical software factory. |
| [templates/](templates/) | Templates for a vessel type, an instance, and a project's `.delta-flume/vessels/README.md`. |
| [LICENSE](LICENSE) | MIT. |
