# Brief for one candidate

We compare layout engines for `canvas` (see `../README.md`), which turns a short text into a page with diagrams. You get one candidate and make it as good as it can be. Others do the same with the other candidates. Nobody is the favourite: find out what yours can really do, and say honestly what it can't.

## What you write

One file, `engines/<name>.mjs` (if it gets long, more files in `engines/<name>/`). Nothing else: don't change the bench, the texts, other engines or anything outside `lab/`. If you think the bench is wrong, say so in your report, with an example.

```js
export { SMALLEST_SCALE } from '../common.mjs';
export async function arrange(graph, direction, before) → [{ tiers, width, height, narrow, direction, places, routes }]
```

- `graph.items`: `[{ id, size(narrow) → {width, height}, items?, node }]`. With `items` it is a frame: `size().width` is its least width (title), and its content starts at least 30 px below its top edge (better 40) and 6 px from the others (better 16). Frames can hold frames.
- `graph.arrows`: `[{ id, from, to, label: {width, height} | null }]`. `from` and `to` can be boxes or frames, also a frame the other end is in, or the same box twice.
- `direction`: `'right'`, `'down'` or undefined, which means you choose.
- Result: `places` is a Map id → `{x, y, width, height}` from the top left of the whole diagram, for frames too. `routes` is a Map arrow id → `{ points, label }`: points from the `from` end to the `to` end, each on the border of its box, and `label` the top left corner `{x, y}` of its text, or null.
- `tiers`: which of the widths `l` (1040), `m` (700), `s` (344) this arrangement is for. Each of the three has to appear exactly once. `common.mjs` has `arrangeWith(place)`, which does the choosing the way canvas does today. You may do it differently if it is better.
- `before` is only given when a box opens: `{ layouts, opened, graph }`, where `layouts` is what you returned for the closed diagram, `opened` is the id of the box that is now a frame, and `graph` the closed diagram. **Everything else should stay as close as possible to where it was** for each width. This is as important as the rest: the planned next step is that a box grows in place on the page. Use what your engine offers for it (fixed or starting positions, order), or your own code.

`engines/elk-like.mjs` and `engines/elk-rust.mjs` show a complete adapter. Packages are in `node_modules` (installed without install scripts). If you need another one, look at it first, tell me in the report, and add it with `bun add --ignore-scripts` only inside `lab/`. No global installs.

## What counts

1. Faults, which should all be 0: boxes that overlap or leave their frame, arrows through boxes or other frames, arrows that don't touch their boxes, slanted lines (only right angles), two arrows on one line, labels on boxes, lines or other labels, less than 10 px of straight line for a tip. `lineOnTitle` is only a blemish.
2. Calm: `openExtra` (pixels the others move beyond what the bigger box needs), `openSwapped` (pairs that changed sides).
3. Easy to read: few crossings, few bends, short arrows, the order the author wrote (from left to right or top to bottom, arrows back must not turn the diagram around), fits 1040, 700 and 344 px.
4. Time, size, license, and how much code of our own it needs. Own code counts against a candidate, because somebody has to maintain it.
5. The same input always gives the same output.

Diagrams of 4 to 15 boxes matter most. 25 is rare, 50 and 100 only show where it breaks.

## Tools (Node 22, run inside `lab/`)

```sh
node bench.mjs <name>                      # all diagrams, one line each, and a summary. --no-big leaves out 50 and 100
node bench.mjs <name> flow design/model    # some of them, with every fault named
node gallery.mjs <name>,elk-rust flow,design/model m out/<name>-1.png   # a screenshot: names, diagrams, width l|m|s. Then Read the PNG
```

Look at the drawings, not only at the numbers: at least `flow`, `arrows`, `design/model`, `status/command`, `architecture/server`, `hub`, `nested`, `parallel`, `longlabels`, `made-12-1`, at `l` and `s`.

Others work on this Mac at the same time, so your time measurements are only rough; the real ones are made later. Don't start more than one heavy process at once, keep each script under a minute, don't start subagents, don't commit anything, don't delete files that aren't yours.

Spend real effort on tuning: try options systematically, look, fix, repeat. Stop when two more rounds bring nothing, or early if the candidate clearly fails a must-have that your own code can't sensibly repair, and then show the evidence.

## Report (short, in plain words)

- What you built: which parts the engine does, which your own code does, and how many lines.
- The JSON summary of the final `node bench.mjs <name>`.
- Strong points, weak spots, and every remaining fault with its reason.
- How opening a box works and how calm it is.
- What you tried that didn't help.
- Size of the library when bundled (minified with esbuild, WebAssembly included, raw and gzip), license, last release, who maintains it.
- Would you pick it? Two sentences, honest.
