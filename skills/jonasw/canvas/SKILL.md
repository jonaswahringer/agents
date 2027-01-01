---
name: canvas
description: Draw a diagram, flow, dashboard, timeline, board or comparison as an interactive page, and show it in the thread. Use when the user says "canvas", "draw", "viz" or "visualize", asks for a diagram, chart or dashboard, wants to see how a codebase or system is built (architecture, C4), or when a diagram would answer faster than text.
---

# Canvas

You describe what to show in a short text file. The `canvas` command turns it into one HTML page with fixed components, so you never write HTML, CSS or coordinates, and every page looks the same.

## Before you draw

The reader's attention is the most expensive thing here. Spend it only on what answers their question.

- **If the request is unclear, ask.** One short question with two or three concrete options, and "Up to you" as the last one. Ask when you can't tell what the page should answer or how deep it should go. Don't ask what you can look up yourself.
- **If they pick "Up to you" or don't know either, decide.** Say in one line what you assumed, then draw.
- **The broader the request, the further out you start.** "Explain the system" gets an overview of about five to seven boxes. "How do retries work?" gets those steps in detail. Offer to go deeper instead of showing everything at once.
- **One page, with one good diagram.** Split it up only when what's necessary doesn't fit.

## Draw

1. Run `canvas guide` once per session. It lists every component and how to write it.
2. Write `<name>.canvas` in your temp folder, or where the user wants to keep it.
3. Run `canvas draw <name>.canvas --repo <repository>`. Problems come back as `file:line: message`, and no page is written until they are fixed. `--repo` is only needed for `source`.
4. Show the page. In T3 Code, call `html_preview` with the path of the page and look at it, then `html_render` with the same path. Elsewhere, give the user the path.

Look at every box that opens, too. `canvas draw <name>.canvas -o look.html --open "box title"` draws a page with that box open.

To change a page, edit the `.canvas` file and draw it again. Never edit the HTML. If the file is gone, `canvas text <page>.html > <name>.canvas` gets it back from the page. T3 Code keeps the pages it showed as `~/.t3/userdata/attachments/<attachmentId>.html`, with the id that `html_render` returned. Before you draw an old one again, check that its facts and `source` lines still hold.

Anyone who gets the page can read its text. Comments (lines that start with #) stay out of it.

If drawing still fails after three tries, stop. Tell the user in plain words what doesn't work and show the messages. Never show an older page as if it were the new one.

If the command is missing, `agents update` installs it. It needs Node 22 and no network.

## Publish

Comms is where finished pages are kept, with a link that also opens on the user's phone. Publish a page there when the user will come back to it, such as a report, a plan or an architecture, or when they ask for a link. Leave out drafts and variants. Still show it in the thread.

1. Title it `<Project> · <topic>`, for example `Loki · network`. Comms sorts pages by the project in front of the dot.
2. Draw it, look at it, then upload the HTML:

   ```sh
   npx postplan@0.0.6 upload <name>.html --api-url https://minj.tail794979.ts.net:8774
   ```

3. Give the user the link, and say that it opens only in their Tailscale network. Say so only after the upload worked.

**To change a published page, keep its link.** Uploading the same file path again adds a version to the same link. If the files are gone, get the text back from the link. `<id>` is the part right after `/d/`:

```sh
curl -fsS <link> -o <name>.html && canvas text <name>.html > <name>.canvas
# edit <name>.canvas, then:
canvas draw <name>.canvas --repo <repository>
npx postplan@0.0.6 upload <name>.html --draft <id> --api-url https://minj.tail794979.ts.net:8774
```

A page with `source` can only be drawn again with a checkout of its repository. Without one, tell the user.

If the upload says that the key is missing, or the service can't be reached, give the user the page without a link and say why. Setup is in the [comms README](../../../tools/comms/README.md).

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

- **Answer first.** Put the answer in `summary`, and leave out what doesn't help to understand it.
- **Small diagrams.** Above about 12 boxes, put the detail into a box's `inside` diagram, which opens in place. List only the box's own parts there, about four side by side at most, and point at what is around the box by its name in quotes: `Arrow("shopper", cart, "order", "asks")`. Leave out arrows too: above about one and a half per box, or when they run across the whole diagram, drop those that the question doesn't need.
- **Short labels.** One to three words on an arrow. Longer explanations go into `text`, which opens when the reader picks the part.
- **Exact words on boxes.** Say what a thing is: an agent is not a model, a page is not a service. The reader takes the word above the title literally.
- **Real things only.** Draw what you read or measured. Say in `note` where numbers come from and when, and what you could not find out. Made-up example data is labelled as such.
- **Traces for what happens.** Name one or two paths the reader will want to follow.

If a component is missing, use the closest one and tell the user what was missing. Don't patch HTML into the page. New components belong in [tools/canvas](../../../tools/canvas/README.md).
