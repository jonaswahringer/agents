# Sandbox demos

## Decision, 28 December 2026

**Use microsandbox for Linux VMs and Tart for macOS VMs, with the same door, logins, permission sets and log.** An agent gets a macOS VM only when its project needs Xcode. Claude Code and Codex both passed the offline agent test on Linux, and Claude Code passed it on macOS. This replaces the earlier `mac-build`, which ran Apple builds on the Mac under a user of their own. It had a weaker wall, and an agent could not try its app in the simulator.

**Settled with the user.** What an agent may reach is written in [permission sets](#permission-sets), one small file each. An agent builds and tests while it works, as a person does. Nothing forces it to: a build that must pass belongs in CI. Private projects may use public package registries through the door, including for new dependencies. This is in the demo only. The real node has one part of it: it asks its runner to clean up, at its start and once a day.

### Where the Linux VM runs

[Microsandbox](https://microsandbox.dev/features/isolation) starts the agent’s Linux VM directly on the host. On Apple silicon it uses Apple’s Hypervisor.framework. On Linux it uses KVM. The extra Linux VM on the M4 was a test machine for the Linux version. A Mac node needs no such extra layer.

[Gondolin](https://github.com/earendil-works/gondolin#readme) also runs a Linux VM directly on Apple silicon. Its distinct advantage here is the documented QEMU software fallback on x86-64 Linux without KVM. That fallback was not tested. Before relying on it, measure a representative job and check network isolation at startup and after wake. Neither Linux guest runs Xcode.

This is a demo. [The actual node](../cmd/delta-flume/node.go) still selects Claude Code and its own sandbox settings. The [demo runner](boxed/runner.go) launches Claude. Codex has a [separate demo](suite/codex.go). The door and the permission sets are only in this demo, not in the node.

### What ran

- **Linux with KVM.** On an M4 Mac mini running macOS 26.6, Apple’s [nested virtualization check](https://developer.apple.com/documentation/virtualization/vzgenericplatformconfiguration) returned true. A temporary VM with two CPUs, 2 GiB RAM, no network adapter and no shared folder booted Debian’s arm64 6.12.117 kernel with Ubuntu Base 24.04.5 userspace. The test user had read/write access to the guest’s KVM device. No changes to the Mac’s accounts, sudo rules or network were needed.
- **Door’s node route, fake node.** [microsandbox 0.8.7](https://github.com/superradcompany/microsandbox/releases/tag/v0.8.7) passed the [session test](session/microsandbox_test.go) twice in the final run. Both the Linux operator and the sandbox user ran as UID 1000. Each fresh sandbox had one CPU and 384 MB, a local Ubuntu image and a dummy public CA. The real `flume done` crossed the pipe to a handler checking a decoy pass, once before sleep and once after wake. The file survived, the sandbox stopped between calls and the final list was empty. This test supplied no external rules. The next one does.
- **Real agent CLIs on Linux, scripted models.** [The offline agent test](suite/offline_test.go) passed once each with Claude Code 2.1.355 (7.7 s) and Codex 0.180.0 (12.2 s), in the same kind of VM. The agent installed a new npm package through the door, used it and ran `flume done`. After sleep and wake the package was still there, the registry still answered and the door still refused an unknown host. The model and the registry were local stand-ins. Git, a real PR, a real model and x86 were not part of it.
- **An iPad and Mac app, the whole way,** in a macOS VM. See [macOS VMs](#macos-vms).
- **Network control.** The sandbox could see an interface and sometimes a default route. [The flag sets policy](https://raw.githubusercontent.com/superradcompany/microsandbox/v0.8.7/docs/cli/sandbox-commands.mdx). A connection to a TCP fixture on the outer Linux VM’s loopback interface was refused under `--no-net`. The same fixture answered from an otherwise identical sandbox with an explicit allow rule. The default profile also refused it. The result was the same after a stop and start. This covered one TCP destination. Other protocols and real internet access remain unverified.
- **Without KVM.** With nesting off, Linux reported no hypervisor mode, `/dev/kvm` was absent and `msb doctor` exited 1. Both attempts to create a sandbox failed before the pipe opened. A Linux machine without KVM can still run the server. With microsandbox selected, send agent work to another node. The server itself was tested with nesting enabled. Advertise agent capacity only after the actual service account passes a boot and door test. Otherwise route to a healthy node or show why work is waiting.
- **Real CLI, separate temporary homes.** In the offline Linux VM the server started, warned about missing `gh`, paired a node by pipe and saved both connections with mode 0600. The regular node refused to start without Claude Code. A trigger for an unregistered project was rejected. Removing the node token removed its listing. This was loopback pairing, not a second physical computer or a completed job.
- **Targeted tests.** On the Mac all demo packages compiled. Eight selected tests passed for the door, public address rules, provider request formats, registry policy and failed creation. The framework’s `TestStatus` and `TestRelay` passed against fakes. This was not the full suite.

The host details, virtualization check, helper comparison and shell checks were observed locally. No raw logs are kept in this folder.

**Earlier work** reported 40/40 whole-system Mac runs with microsandbox, plus Claude Code and Codex with scripted models. No live model, real PR, signing, fresh Mac install, x86 Linux, physical Linux host, production update or uninstall was exercised here. The earlier Linux first-trigger test failure remains unverified. The [Go workload](suite/work.go) downloads an arm64 toolchain unconditionally, so that case needs architecture selection before a full x86 run. A minimal base image needed a CA bundle even for local image import. Include one and check it before scheduling.

### What must change before untrusted work

All findings below remain open. The checks and documentation in this investigation do not change production behavior.

| Priority | Evidence and consequence | Smallest useful change |
|---|---|---|
| High | The [current relay](../internal/relay/relay.go) forwards arbitrary Go paths. The demo’s [command list](boxed/runner.go) excludes that relay, but [package sets](permission/sets) still allow broad reads and two npm audit POSTs. A permitted service can receive data. [Project transfer](boxed/runner.go) includes all origin branches and their histories. | Keep one outbound policy. Allow package metadata and downloads through the door for private projects too. Cache verified artifacts and check digests when available. Resolve new dependencies on demand. Treat publishing and audit uploads as separate permissions. Limit the checkout and history to the unit. |
| High | [The status test](../internal/github/github_test.go) treats one success plus a skip as good and checked. No checks or only skips count as good with an unchecked flag. The [inbox warning](../internal/inbox/page.html) disappears with any success, even if the Apple job was skipped. | Require an explicit success from the expected workflow and publisher for this commit. Fail the final gate on missing, neutral, skipped, cancelled or stale results. [GitHub also permits skipped jobs](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-jobs-with-conditions). |
| Medium | [The runner](boxed/runner.go) logs a failed sleep without changing the result. A resumed disk retains untrusted state. The [door](door/door.go) caps its log at 64 MiB per instance, but each run appends to the same file. | Keep the existing rejection of expired passes and pipe closure on sleep. Verify stop, reconcile on restart and restrict resumes to the same unit and trust policy. Restrict access to full audit addresses, set a total quota and expire logs and finished disks. |

### Smallest design to try

```
agent → door → model, public package registries and flume commands
flume pr → node → push and open or update PR → CI, with the checks that must pass
```

1. **One policy per job.** The node owns credentials and fixes the project, branch, run, allowed output and model. Keep the existing [run pass](../internal/node/answer.go), [output checks](../internal/node/handin.go) and [branch checks](../internal/repo/branch.go). Validate the hand-in against the unit before any push. Treat reports as untrusted content on a separate origin. Keep provider-specific launch and request formats in adapters. The door rebuilds requests to external hosts. The demo runner forwards only listed methods and paths to the node. Bound model cost and request count. A permitted model sees the prompts and code sent to it. Keep public-web research separate from private checkouts.
2. **Allow normal package installs.** Existing and new packages should work without individual prompts. Use the same registry rules for agent and build dependencies. The node can fetch and stage packages for an offline builder. Registry operators can see requested names and versions. Never send private credentials to public registries. A source dependency outside a registry, such as a Git-hosted Swift package, needs its own controlled fetch path.
3. **Build while working.** The agent runs Xcode's commands in its VM as often as it likes. Checks that must pass before a merge are CI's. Keep signing separate after approval, the CI file guard enabled, and workflows triggered by a push isolated too.
4. **Use a macOS VM for Apple projects, with the same door.** See [macOS VMs](#macos-vms). The agent works next to the simulator.

**Next checks.** Try the whole way with a real model. Try CocoaPods and a Swift package from GitHub through the door, and signing.

### What the operator does

These are walkthrough counts, not timed clean installs. One step means one operator action, with a pipeline or a link loop counted once. Assume an existing private connection, a configured project instance, a writable bin directory on PATH and Git, Go, GitHub access and Claude already prepared where needed. External installer, login and OS prompts vary and are excluded.

| Current path | Actions | Prompts in these actions |
|---|---|---|
| Fresh Linux server plus local node | **9** — get source, build, link names, serve, register project, pipe a node token to connect, start node, request inbox link, open it | One token prompt filled by the pipe, zero typed passwords |
| Fresh Mac node joining that server | **6** — get source, build, link names, create a node token on a connected device, connect on Mac, start node | One token paste, zero admin passwords. Same for another Linux node. |
| First job, then a normal day | **2** for a configured manual PR — trigger and decide. **1** for a scheduled successful PR — decide. A new project also needs an instance file reviewed and merged. | No per-command permissions intended. Questions and retries are separate decisions. |
| Central sandbox demo | **5 extra preparations** — install runtime, prepare image, build boxes, link binary and flume binary. Run the test separately. | Linux may require admin help for KVM access. Installing the demo does not switch the normal node. |
| iPhone project | **2** — install Tart and make the image, once per Mac. Its download is 27 GB. Xcode installation is extra. | None. Choosing the macOS VM for a project is not built yet. |

**Proposed onboarding.** Bundle signed, pinned tools and a prebuilt image. Aim for three actions per new node — install, redeem a short-lived pairing code, approve its capabilities. Reuse an existing model connection only through an approved provider interface. Otherwise authorize once per provider. The Linux server also needs a private address and project registration. Use authenticated transport and a dedicated inbox host. Today [connect](../cmd/delta-flume/connect.go) reads a normal input line. A manually pasted token can echo. Automatically test KVM or Apple virtualization, storage, door, model compatibility, Git and required checks before offering capacity.

**Failure and maintenance.** The [node watcher](../internal/node/watch.go) stops a silent agent after 20 minutes or a long run at 1.5 times its allowance. After fixing the cause, retry once from the inbox or with `flume retry`. Failed PR checks have their own [two automatic returns](../internal/unit/lifecycle.go).

The foreground processes need supervision. Updates and removal are manual. Aim for one confirmation per update or removal, with no recurring sandbox prompts.

- **Today, estimate at least four steps per tool update** — pause work, install the new version or rebuild the image, run compatibility checks, resume. Test Claude Code and Codex separately against the same door. For a runtime update, also check old disks, isolation and cleanup. External prompts are unknown.
- **Today, estimate at least five steps to retire one node** — stop taking work, preserve unfinished work, stop the process, revoke its token, remove owned binaries and state. Server retirement also needs a database backup and a decision about project integrations and device access. These counts assume no privileged service installation.
- On failure show the failed stage and remedy. Keep unfinished work. A denied request after an upgrade should name the incompatible component and leave the policy closed.
- Upgrade the CLI, image, door and runtime as a tested set. Drain jobs, back up state, run the offline test and scripted provider checks, then switch. Keep a compatible rollback set. Do not retry with weaker settings.
- On removal drain the node, revoke its token, list unfinished work and preserve it by default. Remove only owned services, binaries and disks. Treat deletion of saved work or the server database as a separate choice. Never remove shared tools or personal logins.

## How the demo works

```
 sandbox (network denied by policy, no shares)          node
┌──────────────────────────────────┐      ┌─────────────────────────┐
│ Claude Code, Codex, npm, git …   │      │ door                    │
│        │                         │ one  │  reads every request    │──▶ registries: reads + npm audits
│      link ───────────────────────┼─pipe─┼▶ passes what is listed  │──▶ the model: thinking only
│        ▲                         │      │  adds the real login    │
│      flume pr                    │      │  writes a log           │──▶ flume (checks, git push)
└──────────────────────────────────┘      └─────────────────────────┘
```

**The door decides which requests pass.** The runtime must block other routes. Its adapter is one small file.

## Parts

| Folder | What it does |
|---|---|
| `door` | The only way out: a web proxy on the node that makes each allowed request anew |
| `box` | The tools: Apple's `container`, microsandbox, Gondolin, Podman (also with gVisor), and Tart for macOS |
| `permission` | Adds up the permission sets of a project. `permission/sets` has those for public packages |
| `session` | One sandbox with its door: open, sleep, wake up, remove |
| `boxed` | Lets the node run its agents this way, through the `Runner` it already has |
| `suite` | The situations, from "does it print" to the whole of delta-flume |
| `fake` | Scripted models, so Claude Code and Codex run for real without a login |
| `image` | What is in the sandbox |

## Try it

Run from this directory. The full suite uses the network, starts test listeners, and creates commits in throwaway repositories. Use a disposable environment. For just the offline session test, build the two parts and skip the `boxes` invocations.

```
go build -o boxes ./cmd/boxes
mkdir -p parts
GOOS=linux CGO_ENABLED=0 go build -o parts/link ./cmd/link
(cd ../.. && GOOS=linux CGO_ENABLED=0 go build -o src/demo/parts/flume ./src/cmd/delta-flume)
PARTS=parts ./boxes -tool apple                                 # or microsandbox, gondolin, podman, gvisor
PARTS=parts ./boxes -tool apple -only walls,agent
OWN=../.. PARTS=parts ./boxes -tool apple -only own              # builds and tests a Go project of yours
```

For the offline check, cache the Go dependencies first. Use a local Linux image matching the binaries’ architecture, with bash, standard utilities, a CA bundle, a non-root user and a writable `/work`. Set `GOARCH` when cross-compiling for a different CPU. With the parts built above, run on the node under its service account.

```sh
msb doctor
GOPROXY=off DEMO_IMAGE=agent-base:1 PARTS="$PWD/parts" go test -count=2 -v ./session -run '^TestMicrosandboxDoor$'
```

`CONTAINER`, `MSB`, `GON`, `GONDOLIN_SDK` and `RUNSC` say where a tool is when it is not on the `PATH`. Gondolin needs a disk image of its own: `image/gondolin.sh`, then `image/gondolin.mjs`.

## Settings that matter

- **Gondolin 0.15.0:** the krun runner left the network open with `netEnabled: false`, including this computer’s services ([upstream report](https://github.com/earendil-works/gondolin/issues/225)). The demo keeps the network on and refuses every request.
- **gVisor:** needs `network=none`, or even `127.0.0.1` is missing, and `overlay2=none`, or files are gone after a sleep. Under a normal user, without systemd, it had to run with `--ignore-cgroups`, so a sandbox could then take all memory.
- **Podman:** has no root for installing system packages, so they belong in the image. The server needs a real init, or ended programs pile up. Under a normal user it did everything that it did under root, limits included.
- **Apple, Gondolin, Podman:** stopping a program from outside leaves what it started. Only stopping the sandbox ends everything, so the runner does that after every run.
- **microsandbox:** a disk has 4 GB by itself. The demo sets 20 GB, which takes from the machine only what is in it. A sandbox also ends after 10 minutes in which nothing of the node is connected to it. That is for one that a crash has left awake. During a run the door's pipe is always connected, so only the node's own limits end a run, and there is nothing to set. Both were tried on 27 December 2026 with a timeout of 15 s: a silent command of 45 s went on, and an abandoned sandbox stopped.
- **Time:** the node kills a run 10 seconds after telling it to stop. Agent and sandbox share these, see `boxed/runner.go`.

## macOS VMs

[The adapter for Tart](box/tart.go) makes a macOS sandbox. Door, logins, log and session are the same as on Linux, without a change. Tests on the M4 Mac mini with 16 GB of memory and a scripted model:

| Test | Result |
|---|---|
| [The offline agent test](suite/offline_test.go), with Claude Code | Passed, also after a sleep |
| [Eleven ways around the door](suite/mac_test.go) (`TestMacWalls`) | None worked, also not as root |
| Claude Code builds an iPhone app, opens it, taps, looks at a screenshot, changes the code and looks again (`TestMacApp`) | Passed with 6 GB: 34 s until the VM was open, then 2 min 16 s |
| Change, build, open and tap, once everything runs | 6.5 to 13 s |
| The real node, up to a pull request, news from the main branch, a stop in the middle, going on after it, and removing the VM (`boxes -only whole`) | Passed, about 48 s for each run |
| The real node with a copy of a real app for iPad and Mac, 31,000 lines (`boxes -only project`) | Passed: found the compiler's error, fixed it, built (15 s), opened it on a simulated iPad, opened the Mac app and handed in, in 3 min |
| In the same app, tap a button on the iPad and run its 72 tests | Passed in a second run, which was stopped after them |

- **Use Tart 2.42.0.** 2.43.0 cuts the pipe after many small writes and after about 32 MB ([issue 1501](https://github.com/openai/tart/issues/1501), [1492](https://github.com/openai/tart/issues/1492)).
- **`tart exec -i` keeps all input in memory** until the VM takes it. The door's traffic is limited by itself. Don't send a big file this way.
- **No network:** the network card gets a socket that nobody reads (`--net-fd`). By default Tart would also share the clipboard and the microphone.
- **`tart stop` cuts the power,** so the adapter runs `sync` first.
- **`tart pull` looks for a login** in Docker's settings and the keychain, also for a public image.
- **The agent can become root in the VM.** The VM is the wall, not the user in it.
- **Clicking in Mac apps** needs a permission that nobody can give in a VM without a screen. [mac.sh](image/mac.sh) gives it. Typing into an app was tried, a click with the mouse was not.
- **The agent's home is the VM user's,** or the simulators are not found.
- **Free disk:** a unit that builds needs about 4 GB more than the image. The node does not check that yet.
- **Keep VMs on a real APFS disk.** A VM started from an APFS disk image on an exFAT SSD crashed the whole Mac (macOS 26.6, a kernel panic in macOS's disk image service, seen once).
- **Nothing ends an abandoned VM** except the node's daily clean-up. Tart has no idle timeout.

Make the image once, then run the tests:

```sh
export TART=/path/to/tart
go run ./cmd/mac-image -claude ~/.local/bin/claude     # makes agent-mac from a 27 GB download
go build -o macparts/link ./cmd/link && (cd ../.. && go build -o src/demo/macparts/flume ./src/cmd/delta-flume)
DEMO_TOOL=tart DEMO_IMAGE=agent-mac PARTS="$PWD/macparts" go test -count=1 -v ./suite -run TestMacWalls
DEMO_TOOL=tart DEMO_XCODE_IMAGE=xcode-mac PARTS="$PWD/macparts" go test -count=1 -v ./suite -run TestMacApp
PARTS=macparts ./boxes -tool tart -image xcode-mac -cpus 4 -memory 6144 -limit 8m -only whole
PARTS=macparts ./boxes -tool tart -image xcode-mac -cpus 6 -memory 8192 -limit 12m -only project -project ~/Projects/app -steps steps
```

`xcode-mac` is a copy of `agent-mac` with an 80 GB disk, prepared by [mac-xcode.sh](image/mac-xcode.sh) from this Mac's own Xcode. Its steps ran one by one, not yet as this script.

## Permission sets

A set is one small file that says what an agent may reach. A project names the sets it needs in `.delta-flume/permissions`, one name in a line, and they add up:

```
npm
playwright
```

| In a set | What it is |
|---|---|
| `hosts` | Sites on the internet, and the requests that each takes |
| `sockets` | Services on this machine: the name that the agent uses, and where the service listens |
| `commands` | Files next to the set that the agent gets on its path |
| `about` | What the agent is told |

Most need only the first:

```yaml
hosts:
  pypi.org: [GET /**]
  files.pythonhosted.org: [GET /**]
```

- **Come with the program:** `npm`, `python`, `go`, `rust` and `playwright`. A project without the file gets all of them. A project with it gets only what it names.
- **System packages** need root, which an agent does not have. They belong in the image, and a project can bring its own.
- **Your own:** a file such as `database.yaml` in the node's folder for sets. One with the name of a built-in set takes its place.
- **An agent cannot give itself more,** because the file counts as it is on the default branch. A project can only name sets, and what is in them is up to the owner of the node.
- **When a set is missing, has a mistake or its service is not running,** the agent does not start, and the run says why.
- **The model is always there.** It needs no set.
- **Go modules** are looked at more closely, whatever set allows Go's proxy, see [golang.go](permission/golang.go).
- **Every website:** a set with the host `"*"` opens them all for reading. Only for work that knows no secrets.

A service gets every request to its name and decides itself what to do. It speaks plain http on its socket. The door logs these requests as it does all others.

## Known limits

- Package paths and audit payloads can carry project data. The log records addresses and byte counts. It cannot prove the payloads were harmless.
- The door only passes what it knows. A new version of Claude Code or Codex can send something new and is then refused, so their versions belong with the door's.
- Codex sums up a long conversation with an ordinary request when its provider has a name of its own, as here. A provider named `OpenAI` was not tried.
- `Any` (every website) is for work that knows no secrets.
- A new Go module gets in only from the large hosts, and only when its name has no capital letters. Others must be in the project's `go.sum` first. The small host of a module that the project has could still be told a text, in a made-up version.
- Podman and Apple's tool set no limit for the disk that a sandbox fills.
- For real use, the node should name the clone and the branch in its `Job`; the runner finds them by itself now.
