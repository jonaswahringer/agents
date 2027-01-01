/* MSAGL (@msagl/core, Microsoft): its layered layout places boxes and labels, frame by frame, its rectilinear router draws the lines. */
import { choose, straighten, TIERS } from '../common.mjs';
import { BY, startOver } from './msagl/layers.mjs';
import { route } from './msagl/lines.mjs';
import { cut, LOOP, open, plan, portOf, ROOT, stretch } from './msagl/plan.mjs';
export { SMALLEST_SCALE } from '../common.mjs';

const MARGIN = 1, NEAR = 7, TRACK = 12, BENDS = [4, 50, 1, 15, 4, 50, 1, 15];

const extent = ({ u, v }, right) => ({ width: Math.ceil((right ? v : u) + 2 * MARGIN), height: Math.ceil((right ? u : v) + 2 * MARGIN) });

/** Draws the lines of a plan, level by level, and turns it into the answer. */
function draw(graph, legs, { u, v, places, labels, ports }, right, bends) {
  const found = new Map(), tight = [], frames = new Set(legs.map(l => l.level)), xy = p => (right ? { x: p.v + MARGIN, y: p.u + MARGIN } : { x: p.u + MARGIN, y: p.v + MARGIN });
  const size = label => (right ? { du: label.height, dv: label.width } : { du: label.width, dv: label.height });
  (function level(items, id) {
    const obstacles = items.map(i => { const p = places.get(i.id); return { id: i.id, l: p.u - 6, r: p.u + p.du + 6, t: p.v - 11, b: p.v + p.dv + 11 }; }), lines = [];
    for (const { arrow: { id: a }, from, to, label } of legs.filter(l => l.level === id)) {
      const end = (item, side) => {
        const p = places.get(item ?? id), u = ports.get(portOf(a, item ?? id, side)), v = side === 'top' ? p.v : p.v + p.dv;
        return item === null || frames.has(item) ? { u, v, of: item, l: u, r: u } : { u, v, of: item, l: p.u + 8, r: p.u + p.du - 8 };
      };
      const start = end(from, from === null ? 'top' : 'bottom'), stop = end(to, to === null ? 'bottom' : 'top');
      if (!label) { lines.push({ id: `${a} ${id}`, from: start, to: stop }); continue; }
      const { u, v, side } = labels.get(a), { du, dv } = size(label), of = `label ${a}`;
      obstacles.push({ id: of, l: side < 0 ? u - du - BY : u - BY, r: side < 0 ? u + BY : u + du + BY, t: v - 5, b: v + dv + 5 });
      lines.push({ id: `${a} ${id}`, from: start, to: { u, v, of, l: u, r: u } }, { id: `${a} ${id} after`, from: { u, v: v + dv, of, l: u, r: u }, to: stop });
    }
    const drawn = lines.length ? route(obstacles, lines, bends) : new Map();
    for (const [k, points] of drawn) found.set(k, points);
    tight.push(...crowded(drawn).map(piece => ({ ...piece, level: id })));
    for (const i of items) if (i.items) level(i.items, i.id);
  })(graph.items, ROOT);

  const routes = new Map();
  for (const { id, from, to, label } of graph.arrows) {
    if (from === to) { routes.set(id, loop(places.get(from), label && size(label))); continue; }
    const mine = legs.filter(l => l.arrow.id === id), points = mine.flatMap(l => [`${id} ${l.level}`, `${id} ${l.level} after`]).flatMap(k => found.get(k) ?? []), at = labels.get(id);
    routes.set(id, { points: mine.some(l => l.turned) ? points.reverse() : points, label: at ? { u: at.side < 0 ? at.u - BY - size(label).du : at.u + BY, v: at.v } : null });
  }
  return {
    tight,
    ...extent({ u, v }, right),
    places: new Map([...places].map(([id, p]) => [id, { ...xy(p), width: right ? p.dv : p.du, height: right ? p.du : p.dv }])),
    routes: new Map([...routes].map(([id, { points, label }]) => [id, { points: clean(straighten(points.map(xy))), label: label && xy(label) }])),
  };
}

/** Which pieces of lines run so close beside each other that they look like one. The router squeezes them when there is no room. */
function crowded(drawn) {
  const pieces = [...drawn].flatMap(([id, points]) => points.slice(1).map((p, i) => {
    const q = points[i], flat = Math.abs(p.v - q.v) < 0.1, [along, at] = flat ? ['u', 'v'] : ['v', 'u'];
    return { arrow: id.split(' ')[0], flat, at: p[at], from: Math.min(p[along], q[along]), to: Math.max(p[along], q[along]) };
  })).sort((a, b) => a.at - b.at);
  return pieces.filter((a, i) => pieces.slice(i + 1).some(b => a.arrow !== b.arrow && a.flat === b.flat && b.at - a.at < (a.flat ? NEAR : 3.5) && Math.min(a.to, b.to) - Math.max(a.from, b.from) > NEAR));
}

/** An arrow from a box to itself, in the room that was kept free beside it. */
function loop({ u, v, du, dv }, label) {
  const side = u + du, middle = v + dv / 2, far = side + LOOP;
  return { points: [{ u: side, v: middle - 10 }, { u: far, v: middle - 10 }, { u: far, v: middle + 10 }, { u: side, v: middle + 10 }], label: label && { u: far + 6, v: middle - label.dv / 2 } };
}

/** Takes out points in the middle of a straight line, and the same point twice. */
function clean(points) {
  const result = [];
  for (const p of points) {
    const q = result.at(-1), o = result.at(-2);
    if (q && q.x === p.x && q.y === p.y) continue;
    if (o && ((o.x === q.x && q.x === p.x) || (o.y === q.y && q.y === p.y))) result.pop();
    result.push(p);
  }
  return result;
}

/**
 * Draws a plan. Where lines are too close above each other, it makes room, and then it tries again with another price for a bend.
 * `plan` goes with the answer, for the time when one of the boxes opens.
 */
function answer(graph, legs, plan, right) {
  let best;
  for (const bends of BENDS) {
    const { tight, ...drawn } = draw(graph, legs, plan, right, bends);
    if (!best || tight.length < best.tight) best = { tight: tight.length, drawn: { ...drawn, plan } };
    if (!tight.length) break;
    const flat = tight.filter(t => t.flat).sort((a, b) => b.at - a.at); // from below, so that the places above stay right
    for (const { level, at } of flat.filter((t, i) => !i || flat[i - 1].at - t.at > TRACK * 2)) plan = stretch(graph, legs, plan, level, at, TRACK);
  }
  return best.drawn;
}

export async function arrange(graph, direction, before) {
  startOver();
  const legs = cut(graph), finish = ({ plan, tiers, narrow, direction }) => ({ ...answer(graph, legs, plan, direction === 'RIGHT'), tiers, narrow, direction });
  if (before) {
    const opened = before.layouts.flatMap(({ plan, tiers, narrow, direction }) => tiers.map(tier => ({ plan: open(graph, legs, plan, before.opened, direction === 'RIGHT', narrow, TIERS.find(t => t.name === tier).width), tier, narrow, direction })));
    return [...Map.groupBy(opened, o => `${o.direction} ${o.narrow} ${o.plan.u} ${o.plan.v}`).values()].map(same => finish({ ...same[0], tiers: same.map(o => o.tier) }));
  }
  const tries = [];
  for (const d of direction ? [direction.toUpperCase()] : ['RIGHT', 'DOWN']) for (const narrow of [false, true]) for (const { width } of TIERS) {
    const p = plan(graph, legs, d === 'RIGHT', narrow, width);
    tries.push({ plan: p, direction: d, narrow, ...extent(p, d === 'RIGHT') });
    if (!p.loose) break; // the width of the page only matters for parts that can go next to each other or not
  }
  return choose(tries).map(finish);
}
