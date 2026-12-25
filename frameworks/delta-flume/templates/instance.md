---
vessel: <type>@<version>
status: active
allowance_minutes: 120
schedule: every sunday at 05:00
---

# <Instance> <type> vessel in <project>

<!-- Copy to <project>/.delta-flume/vessels/<type>/<instance>.md, and write only what is true for this instance. Name it after what it keeps, such as dependencies or docs; the name goes into each unit's key. How to work goes in the project's AGENTS.md when every agent needs it, otherwise in .delta-flume/vessels/README.md.

status: active or paused. While paused, units wait in the queue.
allowance_minutes: how long one unit should take. The agent is told, and is stopped at 1.5 times this.
schedule: when the agent goes on a round, in the server's local time: "every day at 05:00", "every sunday at 05:00" or "every month at 05:00". Leave it out when other triggers bring the work.
needs: add it only when a unit needs a certain machine, such as "needs: macos".
may_change_ci: add "may_change_ci: true" only when its work is the CI itself. A changed workflow runs with the project's secrets as soon as it is pushed, before you have seen it. -->

## Here

<!-- What does this instance do in this project, in one or two lines? -->

## Scope

<!-- Which parts of the project does it cover, and which does it leave alone? It claims no subject another instance of the same type covers; a shared file is fine when each keeps a different part. -->

## Overrides

<!-- Only the policy that differs from the type file, such as a priority or an extra check. Write "None" if nothing differs. -->
