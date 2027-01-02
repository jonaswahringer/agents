# Set up vessels

How to add vessels to a project, whether it runs none yet or already has some. An agent does the work and asks a human at two points; a human can follow it alone.

Result: one `<project>/.delta-flume/vessels/<type>/<instance>.md` per instance the human picks, a `.delta-flume/vessels/README.md` that lists them, and the AGENTS.md and `.gitignore` changes the human approved. After the merge, the delta-flume server gives each instance its work.

```
Survey ─► Page ─► Round 1: pick ─► Check the how ─► Round 2: decide ─► Write ─► Check ─► Hand off ─► merge ─► Switch on
```

## Before you start

You need the project's path. Read in this framework:

1. The [Vessels](README.md#vessels) table and every type file in [vessels/](vessels/). Only a type with a file can get instances.
2. The split and naming rules in [In a project](README.md#in-a-project).
3. [templates/instance.md](templates/instance.md) and [templates/vessels-readme.md](templates/vessels-readme.md).

## 1. Survey

Read the project without asking or changing anything:

1. AGENTS.md, and every file that copies or links it, such as CLAUDE.md.
2. `.delta-flume/vessels/README.md` and every instance in `.delta-flume/vessels/`, if any.
3. Whatever confirms AGENTS.md: package manifests, Makefile, CI config, scripts.
4. The parts of the project: source folders, packages, docs, copied or vendored code, generated files, and anything another person or tool maintains.

Ask before running anything that needs network or secrets, or that changes state.

Then list the candidate instances. For each type with a file, split the project by the rules in In a project, and leave out what an existing instance already covers. Each candidate has a type, a name, a scope, a trigger, and one line on what would go wrong in this project without it. The trigger is a schedule, a scan that hands work in, or nothing when only humans and triage bring some. Check that an agent can do the work from inside its sandbox; [The program](README.md#the-program) says what it can reach. If it can't, leave the candidate out and say why. A triage instance is for the ideas of every project on the server, so suggest one only when no connected project has it. Recommend the candidates the files back. Note work that fits a planned type, such as Testing, apart from the candidates: it gets an instance only once its type file exists.

Done when every part of the project sits in a candidate's scope, an existing instance's scope, or a list of parts no vessel covers, with the reason.

## 2. Page

Write the survey as one HTML page, and give the human a link they can open on the device they read on.

The page shows, in this order:

1. The recommendation: which candidates to start, and whether active or paused.
2. The candidates: type, name, scope, trigger, why, and whether you recommend it.
3. The parts of the project, and which candidate or existing instance covers each, or why none does.
4. The existing instances, which setup leaves unchanged.
5. Work for planned types.

Then ask Round 1, with the user-input tool if there is one: which candidates become instances, several at once, and for each, active or paused. Put the recommended answer first.

Done when the human has picked at least one instance, or decided to stop.

## 3. Check the how

Compare AGENTS.md, `.gitignore` and `.delta-flume/vessels/README.md` with what the picked instances' types need. Write one finding per issue, with its location and a proposed fix.

**Gaps**: what an instance needs and none of them has.

| Need | Check | Goes in |
|---|---|---|
| Build and test commands | They run without prompts, from a clean clone. | AGENTS.md |
| Check | One command checks a change. Once everything is installed, it passes without any network or local server, in less than 10 minutes. | `check` in the instance file |
| Runtime check | One named check proves the app works, beyond the tests. | AGENTS.md |
| Off-limits | Generated, vendored, or externally owned files are named. | AGENTS.md |
| Env vars and secrets | Each is named, with where it comes from. | AGENTS.md if every agent needs it, otherwise `.delta-flume/vessels/README.md` |
| Ignored folders | `.gitignore` names every folder that the build and test commands fill, and none that holds something nobody can make again, such as notes. A node removes ignored folders of waiting units when its disk is nearly full. | `.gitignore` |
| Instance procedures | Commands and steps only this instance uses, such as a sync script and its rules. | `.delta-flume/vessels/README.md` |

**Complexity**: what costs reading time without changing what an agent does.

| Kind | Example |
|---|---|
| Generic | "Write clean code": rules any agent follows anyway. |
| Duplicate | The same rule twice, or AGENTS.md and CLAUDE.md drifting apart. |
| Stale | A command, script or path that no longer exists. |
| Misplaced | Vessel-only steps in AGENTS.md, or what every agent needs in `.delta-flume/vessels/README.md`. |

AGENTS.md is shared. Don't cut what humans or other vessels need.

Back each finding with the repo, for example the script exists in the manifest.

If AGENTS.md or `.delta-flume/vessels/README.md` contains a secret value, stop and tell the user at once.

Done when every finding points to a line in AGENTS.md, `.gitignore`, `.delta-flume/vessels/README.md` or the repo.

## 4. Decide

Add the findings and each picked instance's open questions to the page, each with a recommended answer. Then ask Round 2, with the user-input tool if there is one:

1. Each finding: accept, change, or drop.
2. For each picked instance, the questions below, except those the files you read already answer, and those about a part its type file doesn't have.

| Decides | Question |
|---|---|
| Here | What would go wrong in this project if the instance never ran? |
| Scope | Where would a correct change still hurt, because the code is fragile, owned elsewhere, or about to be rewritten? |
| Overrides | What would you reject even with every check green? |
| Overrides | Which part, if it broke, is critical rather than high? |
| Allowance | How many minutes should one unit take? |
| Schedule | When should the agent look for work itself? Or does something else bring it, such as a scan? |
| Runtime check | What do you do by hand to convince yourself a change works? |
| Secrets | Which credential must never reach an agent, even if the work needs it? |

Ask one instance's questions together. Every question names the line it decides and puts the recommended answer first. Ask for judgment, never for a fact you could look up.

Done when every instance section and every finding has an answer.

## 5. Write

1. For each picked instance, copy [templates/instance.md](templates/instance.md) to `<project>/.delta-flume/vessels/<type>/<instance>.md`, fill it from the answers, and remove the comments.
2. If `<project>/.delta-flume/vessels/README.md` doesn't exist, copy [templates/vessels-readme.md](templates/vessels-readme.md) there, replace its placeholders and remove the comments. Add each new instance to Instances, with its trigger and where it runs.
3. Apply the approved changes to AGENTS.md, `.gitignore` and `.delta-flume/vessels/README.md` and nothing else. Keep each file's existing structure and voice.
4. Above the folders you add to `.gitignore`, say why they are there:

   ```gitignore
   # Made by tools. delta-flume may remove these folders when its disk is nearly
   # full, so keep nothing here that cannot be made again.
   ```

## 6. Check

- Each `vessel` names an existing type and version and matches its instance's folder, each `status` is `active` or `paused`, and each `allowance_minutes` is a number.
- Each `schedule`, where there is one, is like `every sunday at 05:00`, and no scan brings the same work.
- No two instances of one type claim the same subject.
- `git status` lists every file you wrote. A rule in `.gitignore`, such as `research/`, can hide one.
- `.delta-flume/vessels/README.md` lists every instance with its trigger and where it runs, and no `<placeholder>` is left.
- Every command, script and path in AGENTS.md and `.delta-flume/vessels/README.md` exists.
- Neither file holds a secret value.
- Each override changes policy that exists in its type file.

Report what passed, what failed, and what you couldn't check.

## 7. Hand off

Show the diff. Ask before committing, and follow the project's commit conventions.

## 8. Switch on

After the merge, because the server reads the files from the main branch:

1. On a machine that is connected to the server, run `delta-flume project list`. If the project is missing, add it: `delta-flume project add --name <project> --repo <address to clone it from>`.
2. Make sure that a node runs which has what each instance `needs`. What is not its system, such as `docker`, it only has when it was started with `--has docker`. See [The program](README.md#the-program).
3. Check what the picked instances hand in, under [The program](README.md#the-program):
   - Pull requests need the GitHub CLI `gh`, logged in, on each node and on the server's machine.
   - Reports, as from a research instance, need a node that was started with `--report-command`.
4. Make sure that the human has the inbox open on one device, because that is where they accept the work. If not, `delta-flume inbox --name <device>` connects a browser, and the bell in it turns on notifications.
5. Tell the human when the first round of each instance starts, and which instances are paused. To pause one or change its schedule later, change its file; the server follows within minutes of the merge.
6. If another scheduled task already does an instance's work, ask whether to switch that one off. Otherwise both do it.

If the project has no server yet, say so, and stop here: nothing starts before there is one.
