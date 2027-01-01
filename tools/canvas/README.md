# Canvas

Draw diagrams, dashboards, plans and comparisons from a short text file. The result is one HTML page that works offline, on a phone, and inside a T3 Code thread.

```sh
canvas guide                    # how to write the text, with every component
canvas check plan.canvas        # only list the problems
canvas draw plan.canvas         # writes plan.html next to it
canvas text plan.html           # prints the text a page was drawn from
```

Needs Node 22 and no network. `agents update` installs `canvas`; from a checkout, run `tools/canvas/canvas`. The [skill](../../skills/jonasw/canvas/SKILL.md) tells agents when to draw what. [examples/](examples/) has one file for each kind of page.

```
root = Canvas("Checkout", [map], {summary: "Orders go through one API."})
map = Diagram([shopper, api, db], [Arrow(shopper, api, "orders", "asks"), Arrow(api, db, "stores", "writes")])
shopper = Box("shopper", "person")
api = Box("orders API", "api", "Node.js", {source: "src/api.ts:10-32"})
db = Box("orders", "database", "Postgres")
```

## What the reader can do

- **Point at a part** to light up what it is connected to. **Pick it** to read more about it right beside it, with links to the code. Boxes that say "details" and underlined labels have some.
- **Tell arrows apart**: asking, reading, writing, sending, starting and using each look different, and a key explains those in the diagram.
- **Open a box** that has a diagram inside. It grows in place, its parts show up in it, and arrows go on to the part they are about. Everything around it stays, and another click closes it. One box is open at a time, with the boxes it is in. `canvas draw --open "box title"` makes a page that starts with one open.
- **Follow a path** through a diagram, with numbered steps.
- **Zoom and move** a diagram, **sort and search** a table, **read values** off a chart.

Everything works with the keyboard and by touch. Without JavaScript the page still shows its diagrams and tables. Moving parts around and sending changes back to the agent is not built yet.

## Sources

`source: "src/api.ts:10-32"` names the place in the code that a box or arrow is about. Canvas looks it up in `--repo` (the current folder if you leave it out) and refuses to draw if the file or the lines don't exist, or if the file is outside that folder.

On the page it is a link to those lines on GitHub, in the version that was drawn. If that version isn't pushed, or the repository isn't on GitHub, the place stays plain text. The page never contains the code itself.

## Change a page later

A page carries the text it was drawn from, without the comments, so it can be changed when the `.canvas` file is gone:

```sh
canvas text plan.html > plan.canvas
```

This also works with a page downloaded from [comms](../comms/README.md), where finished pages are published. Comms tests itself with real Canvas pages, so a change here that it would refuse, or that would look different there, fails its tests.

Pages from before this was added have no text in them, and the command says so. Whoever gets a page can read its text too.

## How it works

```
plan.canvas ─> language ─> kit ─> model ─> drawing ─> page ─> plan.html
               problems    each   parts,   asks       one file
               with lines  block  links    layout
```

Every folder has one job and uses only those below it in this table. `tests/design.test.mjs` checks that.

| Folder | Its job |
| --- | --- |
| `page/` | The whole page: look, behaviour, and the text it carries. Colours and sizes are only in `theme.css`. `markers.mjs` explains the attributes by which the script finds its way |
| `language/` | Text in, checked content or a list of problems out. Also the guide, and looking up places in code |
| `kit/` | The components: what they accept, how they are explained, what they check. Charts, tables and plans draw themselves here |
| `drawing/` | Turns a system into markup: shapes, arrows, cards, text |
| `layout/` | Gets sizes and returns positions. `widths.mjs` has the contract. `diagram.mjs` is the only file that knows ELK, `room.mjs` makes room when a box opens, and `lines.mjs` straightens arrows and finds what is wrong with them |
| `model/` | What a diagram is about: parts, links, paths, what opens inside a part, and what shows when it is open. No sizes, no markup |

`vendor/` has the third-party code and fonts, bundled and committed, so there is nothing to install.

The text is [OpenUI Lang](https://www.openui.com/). Only its parser is used, when you draw. The page contains no OpenUI code, no React and no network requests. [ELK](https://eclipse.dev/elk/) places the boxes, once for each of three widths, and the page picks the one that fits. A page also carries one arrangement for every box that opens, so each adds about 5 to 50 KB. `canvas draw` says so when a page gets too large for a T3 Code thread (512 KB).

### Add a component

1. Write it in the fitting file in `kit/`, with `component(name, description, { props, check, draw })`. The description is what agents read in `canvas guide`, so say when to use it.
2. Add it to a chapter in `kit/index.mjs`, and to `GROUPS` in `kit/define.mjs` if it can stand on a page or in a diagram. The guide and the checks follow from that.
3. Style it in `page/canvas.css` with the variables of `theme.css`, and use it in an example, which the tests draw at four widths.

### Change the layout engine

Replace `layout/diagram.mjs` with one that keeps to the contract in `layout/widths.mjs`. Nothing else knows ELK. `tests/layout.test.mjs` checks the contract.

### Update the third-party code

Change the version in `vendor/package.json`, delete `vendor/bun.lock`, run `vendor/build.sh` (needs Bun and network), and run the tests. CI builds the bundle again and fails when it isn't the committed one; `CI=1 bun test tests/vendor.test.mjs` does the same here. The licenses are in `vendor/LICENSES`.

## Tests

```sh
cd tools/canvas && bun test     # CHROME picks the browser; without one the browser tests are skipped
SHOTS=/some/folder bun test     # also keeps screenshots
```
