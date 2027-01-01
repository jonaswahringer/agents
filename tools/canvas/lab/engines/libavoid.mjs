/* ELK places the boxes, libavoid draws the lines. When a box opens, our own code makes room for it and libavoid draws the lines again. */
import { backward, choose, TIERS } from '../common.mjs';
import { extent } from './libavoid/geometry.mjs';
import { settle } from './libavoid/labels.mjs';
import { openInPlace } from './libavoid/open.mjs';
import { place } from './libavoid/place.mjs';
import { route } from './libavoid/route.mjs';
export { SMALLEST_SCALE } from '../common.mjs';

/** What the router is asked for, one after the other; the best drawing wins. Avoiding crossings takes libavoid very long in big diagrams. */
const variantsFor = ({ length }) => (length <= 24 ? [{ far: 1000 }, { more: 0 }] : length <= 45 ? [{}, { more: 0 }] : length <= 80 ? [{ more: 0 }] : [{ more: 0, crossing: 0 }]);

/** skeleton: where boxes, frames and labels are. Returns the whole arrangement, and how bad it looks (see labels.mjs). */
function draw(graph, skeleton, direction, narrow) {
  const back = backward(graph.arrows);
  const { lines, labels, worth } = variantsFor(graph.arrows).map(options => {
    const lines = route(graph, skeleton, direction, back, options);
    return { lines, ...settle(graph, skeleton, lines, narrow) };
  }).reduce((a, b) => (b.worth < a.worth ? b : a));
  // Lines may go around the outside, so the size is only known now.
  const { left, top, width, height } = extent([...skeleton.places.values(), ...labels.values(), ...[...lines.values()].flat()]), move = p => ({ ...p, x: p.x - left + 1, y: p.y - top + 1 });
  return {
    layout: {
      places: new Map([...skeleton.places].map(([id, p]) => [id, move(p)])),
      routes: new Map(graph.arrows.map(a => [a.id, { points: lines.get(a.id).map(move), label: labels.has(a.id) ? move(labels.get(a.id)) : null }])),
      width: Math.ceil(width + 2), height: Math.ceil(height + 2), narrow, direction,
    }, worth,
  };
}

export async function arrange(graph, direction, before) {
  if (before) return open(graph, before);
  const tries = [];
  for (const d of direction ? [direction.toUpperCase()] : ['RIGHT', 'DOWN']) for (const narrow of [false, true]) {
    const skeleton = await place(graph, d, narrow), { width, height } = extent([...skeleton.places.values(), ...skeleton.labels.values()]);
    tries.push({ skeleton, width: width + 2, height: height + 2, narrow, direction: d });
  }
  // The lines hardly change the size, so only what is used gets lines.
  return choose(tries).map(({ tiers, skeleton, narrow, direction }) => ({ tiers, ...draw(graph, skeleton, direction, narrow).layout }));
}

async function open(graph, { layouts, opened }) {
  const done = [];
  for (const before of layouts) for (const tier of before.tiers) {
    const skeletons = await openInPlace({ graph, before, opened, width: TIERS.find(t => t.name === tier).width, place });
    let best, least = Infinity;
    for (const s of skeletons) { // the cheapest first, so it can stop early
      if (s.price >= least) break;
      const { layout, worth } = draw(graph, s, before.direction, before.narrow), price = s.price + worth * 0.01;
      if (price < least) { least = price; best = layout; }
    }
    done.push({ tiers: [tier], ...best });
  }
  return done;
}
