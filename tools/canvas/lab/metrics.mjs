/* Measures an arrangement from its numbers alone, the same way for every engine. */
import { all } from './graphs.mjs';
import { backward, cost, SMALLEST_SCALE, TIERS } from './common.mjs';

const EPS = 1.5;
const sides = ({ x, y, width, height }) => ({ l: x, t: y, r: x + width, b: y + height });
const overlap = (a, b, slack = 1) => { const p = sides(a), q = sides(b); return p.l < q.r - slack && q.l < p.r - slack && p.t < q.b - slack && q.t < p.b - slack; };
const inside = (a, b, slack = 1) => { const p = sides(a), q = sides(b); return p.l >= q.l - slack && p.t >= q.t - slack && p.r <= q.r + slack && p.b <= q.b + slack; };
const middle = ({ x, y, width, height }) => ({ x: x + width / 2, y: y + height / 2 });
const middling = list => { const s = [...list].sort((a, b) => a - b); return s.length ? (s[s.length - 1 >> 1] + s[s.length >> 1]) / 2 : 0; };

/** The part of a segment inside a box, as a length. */
function within(a, b, box, shrink) {
  const { l, t, r, b: bottom } = sides(box), L = l + shrink, T = t + shrink, R = r - shrink, B = bottom - shrink;
  if (L >= R || T >= B) return 0;
  let from = 0, to = 1;
  for (const [p, d, lo, hi] of [[a.x, b.x - a.x, L, R], [a.y, b.y - a.y, T, B]]) {
    if (Math.abs(d) < 1e-9) { if (p <= lo || p >= hi) return 0; continue; }
    const u = (lo - p) / d, v = (hi - p) / d;
    from = Math.max(from, Math.min(u, v)); to = Math.min(to, Math.max(u, v));
  }
  return to > from ? (to - from) * Math.hypot(b.x - a.x, b.y - a.y) : 0;
}
const segments = points => points.slice(1).map((p, i) => [points[i], p]).filter(([a, b]) => Math.hypot(a.x - b.x, a.y - b.y) > 0.01);
const cross = (o, a, b) => (a.x - o.x) * (b.y - o.y) - (a.y - o.y) * (b.x - o.x);
/** A real crossing: each segment has the ends of the other on both sides. Touching at a bend counts through the neighbours, so points are nudged. */
const crosses = ([a, b], [c, d]) => cross(a, b, c) * cross(a, b, d) < 0 && cross(c, d, a) * cross(c, d, b) < 0;
/** How long two segments lie on top of each other. */
function shared([a, b], [c, d]) {
  const length = Math.hypot(b.x - a.x, b.y - a.y), u = { x: (b.x - a.x) / length, y: (b.y - a.y) / length };
  const off = p => Math.abs((p.x - a.x) * u.y - (p.y - a.y) * u.x), at = p => (p.x - a.x) * u.x + (p.y - a.y) * u.y;
  if (off(c) > 3 || off(d) > 3) return 0;
  return Math.max(0, Math.min(length, Math.max(at(c), at(d))) - Math.max(0, Math.min(at(c), at(d))));
}
const nudge = points => points.map(p => ({ x: p.x + 0.0137, y: p.y + 0.0071 }));

/** Faults (should be 0) and costs (less is better) of one arrangement. */
export function measure(graph, layout) {
  const items = all(graph.items), parents = new Map();
  (function up(list, above) { for (const i of list) { parents.set(i.id, above); if (i.items) up(i.items, [...above, i.id]); } })(graph.items, []);
  const place = id => layout.places.get(id), leaves = items.filter(i => !i.items), frames = items.filter(i => i.items);
  const faults = { missing: 0, boxesOverlap: 0, outsideFrame: 0, outsidePage: 0, throughBox: 0, throughFrame: 0, loose: 0, slanted: 0, noTipRoom: 0, sharedLine: 0, labelMissing: 0, labelOnBox: 0, labelOnLabel: 0, labelOnLine: 0, labelOnFrame: 0, labelFar: 0, labelOut: 0, lineOnTitle: 0 };
  const say = [], fault = (name, text) => { faults[name]++; say.push(`${name}: ${text}`); };

  for (const i of items) {
    const p = place(i.id), size = i.size(layout.narrow);
    if (!p || ![p.x, p.y, p.width, p.height].every(Number.isFinite)) { fault('missing', i.id); return { faults, say, broken: true }; }
    if (!i.items && (Math.abs(p.width - size.width) > 1 || Math.abs(p.height - size.height) > 1)) fault('missing', `${i.id} has the wrong size`);
    if (i.items && p.width < size.width - 1) fault('missing', `frame ${i.id} is narrower than its title`);
    if (!inside(p, { x: 0, y: 0, width: layout.width, height: layout.height }, 1.5)) fault('outsidePage', i.id);
    const parent = parents.get(i.id).at(-1), f = parent && place(parent);
    if (f && !(inside(p, { x: f.x + 6, y: f.y + 30, width: f.width - 12, height: f.height - 36 }))) fault('outsideFrame', `${i.id} in ${parent}`);
  }
  for (let i = 0; i < items.length; i++) for (let j = i + 1; j < items.length; j++) {
    const a = items[i].id, b = items[j].id;
    if (parents.get(a).includes(b) || parents.get(b).includes(a)) continue;
    if (overlap(place(a), place(b))) fault('boxesOverlap', `${a} and ${b}`);
  }

  const title = f => { const p = place(f.id); return { x: p.x + 12, y: p.y + 12, width: f.size(layout.narrow).width - 24, height: 18 }; };
  const lines = new Map(), back = backward(graph.arrows);
  let bends = 0, length = 0, ideal = 0, against = 0, forward = 0;
  for (const a of graph.arrows) {
    const route = layout.routes.get(a.id);
    if (!route || route.points.length < 2 || !route.points.every(p => Number.isFinite(p.x) && Number.isFinite(p.y))) { fault('missing', `arrow ${a.id}`); return { faults, say, broken: true }; }
    const { points } = route, segs = segments(points), name = `${a.from}→${a.to}`;
    lines.set(a.id, segs);
    for (const [end, p] of [[a.from, points[0]], [a.to, points.at(-1)]]) {
      const s = sides(place(end)), choice = items.find(i => i.id === end).node.typeName === 'Choice' ? 17 : 0; // its left and right are tips
      const near = p.x >= s.l - EPS && p.x <= s.r + EPS && p.y >= s.t - EPS && p.y <= s.b + EPS && Math.min(Math.abs(p.x - s.l), Math.abs(p.x - s.r), Math.abs(p.y - s.t), Math.abs(p.y - s.b)) <= EPS + choice;
      if (!near) fault('loose', `${name} at ${end}`);
    }
    for (const i of leaves) {
      const own = i.id === a.from || i.id === a.to, choice = i.node.typeName === 'Choice' ? 17 : 0;
      if (segs.reduce((sum, [p, q]) => sum + within(p, q, place(i.id), own ? 2 + choice : 1), 0) > 1) fault('throughBox', `${name} through ${i.id}`);
    }
    for (const f of frames) {
      const related = [a.from, a.to].some(e => e === f.id || parents.get(e).includes(f.id));
      if (!related && segs.reduce((sum, [p, q]) => sum + within(p, q, place(f.id), 1), 0) > 1) fault('throughFrame', `${name} through ${f.id}`);
      if (segs.some(([p, q]) => within(p, q, title(f), 0) > 1)) fault('lineOnTitle', `${name} on ${f.id}`);
    }
    if (segs.some(([p, q]) => Math.abs(p.x - q.x) > 0.6 && Math.abs(p.y - q.y) > 0.6)) fault('slanted', name);
    const first = segs[0], last = segs.at(-1), long = ([p, q]) => Math.hypot(p.x - q.x, p.y - q.y);
    if (Math.min(long(first), long(last)) < 9.99) fault('noTipRoom', name); // 10, but 9.999999999999972 is 10 too
    bends += Math.max(0, segs.length - 1);
    length += segs.reduce((sum, s) => sum + long(s), 0);
    const p = sides(place(a.from)), q = sides(place(a.to)), gap = Math.max(0, q.l - p.r, p.l - q.r) + Math.max(0, q.t - p.b, p.t - q.b);
    ideal += Math.max(20, gap);
    if (a.from !== a.to && !back.has(a.id) && !parents.get(a.from).includes(a.to) && !parents.get(a.to).includes(a.from)) {
      forward++;
      const u = middle(place(a.from)), v = middle(place(a.to));
      if (layout.direction === 'DOWN' ? v.y < u.y : layout.direction === 'RIGHT' ? v.x < u.x : v.x < u.x && v.y < u.y) against++;
    }
  }

  let crossings = 0;
  for (let i = 0; i < graph.arrows.length; i++) for (let j = i + 1; j < graph.arrows.length; j++) {
    const a = graph.arrows[i], b = graph.arrows[j], A = lines.get(a.id), B = segments(nudge(layout.routes.get(b.id).points));
    for (const s of A) for (const t of B) if (crosses(s, t)) crossings++;
    // Up to 12 pixels at a shared end are fine, more makes two arrows look like one.
    if (A.reduce((sum, s) => sum + lines.get(b.id).reduce((n, t) => n + shared(s, t), 0), 0) > 12) fault('sharedLine', `${a.from}→${a.to} and ${b.from}→${b.to}`);
  }

  // Neighbours in one row, with the same frame around them and no way along the arrows from one to the other, should stand as they were written.
  const next = new Map(), leads = (from, to, seen = new Set()) => from === to || (!seen.has(from) && (seen.add(from), (next.get(from) ?? []).some(n => leads(n, to, seen))));
  for (const { from, to } of graph.arrows) next.set(from, [...next.get(from) ?? [], to]);
  let rows = 0, disordered = 0;
  for (let i = 0; i < items.length; i++) for (let j = i + 1; j < items.length; j++) {
    const a = items[i].id, b = items[j].id;
    if (parents.get(a).at(-1) !== parents.get(b).at(-1) || leads(a, b) || leads(b, a)) continue;
    const p = sides(place(a)), q = sides(place(b)), besides = p.t < q.b && q.t < p.b, above = p.l < q.r && q.l < p.r;
    if (!besides && !above) continue;
    rows++;
    if (besides ? p.l > q.l : p.t > q.t) disordered++;
  }

  const labels = graph.arrows.filter(a => a.label).map(a => ({ a, at: layout.routes.get(a.id).label }));
  for (const { a, at } of labels) {
    const name = `"${a.text}" ${a.from}→${a.to}`;
    if (!at || !Number.isFinite(at.x) || !Number.isFinite(at.y)) { fault('labelMissing', name); continue; }
    const box = { x: at.x, y: at.y, ...a.label }, text = { x: at.x + 2, y: at.y + 2, width: a.label.width - 4, height: a.label.height - 4 };
    for (const i of leaves) if (overlap(text, place(i.id))) fault('labelOnBox', `${name} on ${i.id}`);
    for (const f of frames) {
      const s = sides(place(f.id)), t = sides(text), e = [[{ x: s.l, y: s.t }, { x: s.r, y: s.t }], [{ x: s.r, y: s.t }, { x: s.r, y: s.b }], [{ x: s.l, y: s.b }, { x: s.r, y: s.b }], [{ x: s.l, y: s.t }, { x: s.l, y: s.b }]];
      if (e.some(([p, q]) => within(p, q, text, 0) > 0) || (t.l < title(f).x + title(f).width && overlap(text, title(f)))) fault('labelOnFrame', `${name} on ${f.id}`);
    }
    for (const other of labels) if (other.a.id > a.id && other.at && overlap(text, { x: other.at.x + 2, y: other.at.y + 2, width: other.a.label.width - 4, height: other.a.label.height - 4 })) fault('labelOnLabel', `${name} and "${other.a.text}"`);
    for (const [id, segs] of lines) if (segs.some(([p, q]) => within(p, q, text, 1) > 0)) fault('labelOnLine', `${name} on ${id === a.id ? 'its own arrow' : id}`);
    const c = sides(box), distance = Math.min(...lines.get(a.id).map(([p, q]) => {
      const dx = Math.max(0, c.l - Math.max(p.x, q.x), Math.min(p.x, q.x) - c.r), dy = Math.max(0, c.t - Math.max(p.y, q.y), Math.min(p.y, q.y) - c.b);
      return Math.hypot(dx, dy);
    }));
    if (distance > 14) fault('labelFar', `${name}, ${Math.round(distance)} pixels`);
    if (!inside(text, { x: 0, y: 0, width: layout.width, height: layout.height }, 2)) fault('labelOut', name);
  }
  return { faults, say, crossings, bends, length: Math.round(length), detour: length / Math.max(1, ideal), rows, disordered, against, forward, arrows: graph.arrows.length, width: layout.width, height: layout.height };
}

/** All three widths of a graph. An arrangement that is used for two widths counts twice, as readers see it twice. */
export function measureAll(graph, layouts) {
  return TIERS.map(tier => {
    const layout = layouts.find(l => l.tiers.includes(tier.name));
    if (!layout) throw new Error(`Nothing for width ${tier.width}`);
    return { tier: tier.name, room: tier.width, direction: layout.direction, scale: Math.max(SMALLEST_SCALE, Math.min(1, tier.width / layout.width)), scrolls: layout.width * SMALLEST_SCALE > tier.width + 1, cost: cost(layout, tier.width), ...measure(graph, layout) };
  });
}

/**
 * How calm it is when box `id` opens. Positions are compared after the best common shift, because a page can scroll.
 * extra       how far they moved beyond what the bigger box needs, on average. Opening has to push what is right of the box
 *             or below it, by at most as much as the box grew; anything else is unrest. 0 is perfectly calm.
 * mean, max   how far the middles of the other boxes moved, in pixels
 * swapped     pairs that changed sides: what was left is now right, or what was above is now below
 */
export function movement(before, after, id, graphClosed) {
  const ids = all(graphClosed.items).filter(i => !i.items && i.id !== id).map(i => i.id);
  return TIERS.map(({ name }) => {
    const a = before.find(l => l.tiers.includes(name)).places, bLayout = after.find(l => l.tiers.includes(name)), b = bLayout.places;
    const move = ids.map(i => { const p = middle(a.get(i)), q = middle(b.get(i)); return { x: q.x - p.x, y: q.y - p.y }; });
    const shift = { x: middling(move.map(m => m.x)), y: middling(move.map(m => m.y)) };
    const far = move.map(m => Math.hypot(m.x - shift.x, m.y - shift.y));
    const o = sides(a.get(id)), O = sides(b.get(id)), grew = { x: Math.max(0, O.r - O.l - o.r + o.l), y: Math.max(0, O.b - O.t - o.b + o.t) };
    const outside = (v, most) => (v < 0 ? -v : Math.max(0, v - most));
    const extra = ids.map(i => {
      const p = sides(a.get(i)), q = sides(b.get(i));
      return Math.hypot(outside(q.l - p.l - O.l + o.l, p.r <= o.l + 1 ? 0 : grew.x), outside(q.t - p.t - O.t + o.t, p.b <= o.t + 1 ? 0 : grew.y));
    });
    let swapped = 0;
    const list = [...ids, id];
    for (let i = 0; i < list.length; i++) for (let j = i + 1; j < list.length; j++) {
      const [p, q, r, s] = [a.get(list[i]), a.get(list[j]), b.get(list[i]), b.get(list[j])].map(sides);
      const was = (u, v) => [u.r <= v.l + 1 ? 1 : v.r <= u.l + 1 ? -1 : 0, u.b <= v.t + 1 ? 1 : v.b <= u.t + 1 ? -1 : 0];
      const [x, y] = was(p, q), [X, Y] = was(r, s);
      if (x * X < 0 || y * Y < 0) swapped++;
    }
    return { tier: name, extra: extra.length ? extra.reduce((x, y) => x + y, 0) / extra.length : 0, mean: far.length ? far.reduce((x, y) => x + y, 0) / far.length : 0, max: Math.max(0, ...far), swapped, pairs: list.length * (list.length - 1) / 2 };
  });
}
