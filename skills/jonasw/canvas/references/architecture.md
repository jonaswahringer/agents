# Draw the architecture of a codebase

The picture is only as good as what you read. Every box and arrow needs a place in the code that shows it.

## Find out

1. Note the question, the checkout and the commit. Read the repository's own instructions.
2. Find what runs: entry points, services, jobs, and what starts them.
3. Follow one real behaviour from its caller to where data is stored or sent. This shows more than a list of folders.
4. Treat documents as claims. When they disagree with the code, draw the code and mention it.

## Draw

Start with one overview and go deeper only where it helps, with `inside`:

| Level | Boxes |
| --- | --- |
| Overview | People, the system, and the systems it depends on |
| Inside the system | Apps, services and data stores |
| Inside an app | Its main parts, by responsibility |

These are the first three levels of C4. In C4, a container is an app or a data store, not a Docker container.

- A `Frame` is a real border: a system, a machine, a network. What the team doesn't own stays outside of it, with `outside: true`.
- A folder is not automatically a part, and a library is not a service.
- Show what it is built with. A framework, parser or engine that does real work gets a box with its own name, in the overview. Don't hide it in a detail.
- Use names from the code. An invented example file or product looks like a part of the system.
- An arrow points from the one that acts. Pick its `action` from the code: does the caller wait for an answer, change data, or hand something over and go on? The label says what it is about: "orders", "sign-in".
- Give `source` to boxes and to arrows, as `path:10-30`. The reader gets a link to those lines on GitHub, and `canvas` refuses places that don't exist. It doesn't show code, so say in `text` what it does.
- Name a `Trace` after the behaviour you followed, such as "a user signs in".

## Stay honest

- Say "read from the code, not run" in `note` if you didn't run it.
- Configured is not deployed. Say which one you know.
- A missing link stays missing: leave the arrow out, mark the box with `mark: "problem"` and say in `text` what you couldn't find.
