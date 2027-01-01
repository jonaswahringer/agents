/* Graphviz (@viz-js/viz): dot decides the ranks, the order and the place on each rank. The lines are ours, see graphviz/. */
import { cost, TIERS } from '../common.mjs';
import { model, ranks, stops, wrap } from './graphviz/model.mjs';
import { draw } from './graphviz/lines.mjs';
import { open } from './graphviz/open.mjs';
import { order, refine } from './graphviz/place.mjs';
export { SMALLEST_SCALE } from '../common.mjs';

// Dot has two ways to rank boxes in frames, and neither is always better. `wrap` keeps ranks narrow, for phones.
const WAYS = [{ newrank: true }, { newrank: false }, { newrank: true, wrap: 200 }, { newrank: true, wrap: 330 }, { newrank: false, wrap: 330 }];
const made = new WeakMap(); // what an arrangement was drawn from, for opening a box in it later

export async function arrange(graph, direction, before) {
  if (before) return before.layouts.map(layout => opened(graph, layout, before.opened));
  const found = new Map([true, false].map(newrank => [newrank, ranks(model(graph, true, false), { newrank })])), tries = [];
  for (const d of direction ? [direction.toUpperCase()] : ['RIGHT', 'DOWN']) for (const narrow of [false, true]) for (const way of WAYS) {
    if (way.wrap && d !== 'DOWN') continue;
    const m = model(graph, d === 'DOWN', narrow), rank = way.wrap ? wrap(m, found.get(way.newrank), way.wrap) : new Map(found.get(way.newrank)), layers = rank && stops(m, rank);
    if (!layers) continue;
    const s = { ...layers, tight: narrow || way.wrap ? 16 : 3 };
    refine(s, order(s));
    tries.push({ ...draw(s), narrow, direction: d, s, wrapped: !!way.wrap });
  }
  return choose(tries);
}

/** Like canvas chooses today, but a drawing that is easier to follow may be a bit bigger. */
function choose(tries) {
  const bends = t => [...t.routes.values()].reduce((n, r) => n + r.points.length - 2, 0);
  const price = (t, room) => cost(t, room) + 0.05 * t.crossings + 0.01 * bends(t) + (t.wrapped ? 0.15 : 0) + 3 * t.through;
  const chosen = new Map();
  for (const { name, width } of TIERS) {
    const best = tries.reduce((a, b) => (price(b, width) < price(a, width) ? b : a));
    chosen.set(best, [...chosen.get(best) ?? [], name]);
  }
  return [...chosen].map(([{ s, ...layout }, tiers]) => { const l = { ...layout, tiers }; made.set(l, s); return l; });
}

function opened(graph, layout, id) {
  const { tiers, narrow, direction } = layout, s = open(made.get(layout), graph, id, narrow);
  const l = { ...draw(s), tiers, narrow, direction };
  made.set(l, s);
  return l;
}
