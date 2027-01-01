# Layout engine test

**Result (2027-01-01):** ELK with tuned settings is recommended. dagre is the alternative. `page.html` shows both and says why.

Nothing here is part of canvas. Canvas itself was not changed.

## Use it

Run `bun install --ignore-scripts` in this folder first.

| To | Run |
| --- | --- |
| Build the page again | `ELKJS=1 node page.mjs page.html` |
| See faults and movement of one engine | `node bench.mjs dagre` |
| Compare engines in one table | `node compare.mjs elk-once elk dagre` |
| Measure drawing time | `node time.mjs elk`, `node time-open.mjs elk` |
| Attack an engine with awkward diagrams | `node attack/attack.mjs elk 1 360`, then `node attack/tally.mjs elk out/attack-elk-1.jsonl` |
| Draw with another engine in canvas | `ENGINE=dagre node --import ./lab/swap.mjs canvas.mjs draw x.canvas`, from `tools/canvas` |

`ELKJS=1` uses elkjs, as canvas does. Without it, ELK runs in the faster Rust build.

## Files

- `attack/again.mjs` draws the diagrams in `attack/small/` again. It also lists small flaws that the other checks do not count as faults.
- `engines/` has one file per engine, plus a folder with our own code for it. All have the same `arrange(graph, direction, before)`. `BRIEF.md` describes it.
- `engines/elk-today.mjs` and `swap.mjs` use `src/layout.mjs`. They need a change once canvas has `layout/widths.mjs`.
- `graphs.mjs`, `generate.mjs` and `texts/` are the test diagrams. `metrics.mjs` finds the faults.
- `attack/elk-breaks.md` lists the smallest diagrams that broke ELK, from before the repair. `attack/small/` has them as files; `d-` is dagre.
- `out/` is for results and is not committed.
