# Draw the architecture of a codebase

The diagram is only as good as what you read. Every box and arrow needs a place in the code that shows it.

## Find out

1. Note the question, the checkout and the commit. Run `git fetch`, then compare it with the default branch (`git log --oneline HEAD..origin/main`). If it is behind or on another branch, say in `note` which one you drew. Read the repository's own instructions.
2. Find what runs: entry points, services, jobs, and what starts them.
3. Follow one real behaviour from its caller to where data is stored or sent. This shows more than a list of folders.
4. Treat documents as claims. When they disagree with the code, draw the code and mention it.

## Draw

Start with the overview, and stop there unless the question needs more. Put what only some readers want into `text`, which opens with a click. Go deeper only where it helps, with `inside`. The box opens in place, so the reader keeps the overview. What belongs to another system stays outside: list it in the overview, and point at it from inside by its name in quotes:

| Level | Boxes |
| --- | --- |
| Overview | People, the system, and the systems it depends on |
| Inside the system | Apps, services and data stores |
| Inside an app | Its main parts, by responsibility |

These are the first three levels of C4. In C4, a container is an app or a data store, not a Docker container.

- A `Frame` is a real border: a system, a machine, a network. What the team doesn't own stays outside of it, with `outside: true`.
- A folder is not automatically a part, and a library is not a service.
- Show what it is built with. A framework, parser or engine that does real work gets a box with its own name, in the overview. Don't hide it in a detail.
- Use names from the code. An invented example file or product looks like a part of the system. If you need an example, take one that happened.
- Don't expect the reader to know a library. Say what it is, what it does here and why it was chosen, and link to its repository. If nobody knows why, say that.
- Show what happens when something goes wrong: who notices, who tries again and how often, and what the user sees. Add one real message.
- An arrow points from the one that acts. Pick its `action` from the code: does the caller wait for an answer, change data, or hand something over and go on? The label says what it is about: "orders", "sign-in".
- Give `source` to boxes and to arrows, as `path:10-30`. Look the line numbers up right before you write them. The reader gets a link to those lines on GitHub, and `canvas` refuses places that don't exist. It doesn't show code, so say in `text` what it does.
- Name a `Trace` after the behaviour you followed, such as "a user signs in". To show its steps inside a box as well, give the `inside` diagram a trace with the same name. It takes over while the box is open.

## Stay honest

- Say "read from the code, not run" in `note` if you didn't run it.
- Configured is not deployed. Say which one you know.
- A missing link stays missing: leave the arrow out, mark the box with `mark: "problem"` and say in `text` what you couldn't find.
