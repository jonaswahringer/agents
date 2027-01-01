---
name: canvas
description: Draw a diagram, flow, dashboard, timeline, board or comparison as an interactive page, and show it in the thread. Use when the user says "canvas", "draw", "viz" or "visualize", asks for a diagram, chart or dashboard, wants to see how a codebase or system is built (architecture, C4), or when a picture would answer faster than text.
---

# Canvas

You describe what to show in a short text file. The `canvas` command turns it into one HTML page with fixed components, so you never write HTML, CSS or coordinates, and every picture looks the same.

## Draw

1. Run `canvas guide` once per session. It lists every component and how to write it.
2. Write `<name>.canvas` in your temp folder, or where the user wants to keep it.
3. Run `canvas draw <name>.canvas --repo <repository>`. Problems come back as `file:line: message`, and no page is written until they are fixed. `--repo` is only needed for `source`.
4. Show the page. In T3 Code, call `html_preview` with the path of the page and look at it, then `html_render` with the same path. Elsewhere, give the user the path.

To change a picture, edit the `.canvas` file and draw it again. Never edit the page. If the file is gone, `canvas text <page>.html > <name>.canvas` gets it back from the page. T3 Code keeps the pages it showed as `~/.t3/userdata/attachments/<attachmentId>.html`, with the id that `html_render` returned. Before you draw an old one again, check that its facts and `source` lines still hold.

Anyone who gets the page can read its text, comments included, so keep private notes out of it.

If drawing still fails after three tries, stop. Tell the user in plain words what doesn't work and show the messages. Never show an older page as if it were the new one.

If the command is missing, `agents update` installs it. It needs Node 22 and no network.

## Choose what to draw

| The user wants to know | Draw |
| --- | --- |
| What is there, and what talks to what | `Diagram`, with a `Frame` for each machine or system |
| How a decision or process goes | `Diagram` with `Choice`, steps and `direction: "down"` |
| What happens in which order | `Sequence` |
| How much, or how it changed | `Stats`, `Bars`, `Lines`, `Table` |
| What happens when, and what is left | `Timeline`, `Board` |
| Which one to take | `Compare`, with your `pick` |

For the architecture of a codebase, read [references/architecture.md](references/architecture.md) first.

Use another skill for these: `viz-changeset` for what a branch or PR changed, `html-communication` for a document that is mostly text.

## Make it good

- **One question per page.** Put the answer in `summary`, and leave out what doesn't help to answer it.
- **Small pictures.** Above about 12 boxes, put the detail into a box's `inside` diagram. Leave out arrows too: above about one and a half per box, or when they run across the whole picture, drop those that the question doesn't need.
- **Short labels.** One to three words on an arrow. Longer explanations go into `text`, which opens when the reader picks the part.
- **Exact words on boxes.** Say what a thing is: an agent is not a model, a page is not a service. The reader takes the word above the title literally.
- **Real things only.** Draw what you read or measured. Say in `note` where numbers come from and when, and what you could not find out. Made-up example data is labelled as such.
- **Traces for what happens.** Name one or two paths the reader will want to follow.

If a component is missing, use the closest one and tell the user what was missing. Don't patch HTML into the page. New components belong in [tools/canvas](../../../tools/canvas/README.md).
