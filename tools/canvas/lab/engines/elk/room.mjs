/* Opens a box without arranging the rest again: what is behind it or beside it moves away by as much as the box grows, and lines get longer. */
import { all, inspector, meets, sides, tidy, TIP } from './slide.mjs';

const SIZE = { x: 'width', y: 'height' };

/** Where an arrow touches the box: the side, as ELK calls it, and the point. */
export function touching(place, p) {
  const s = sides(place), far = { WEST: p.x - s.l, EAST: s.r - p.x, NORTH: p.y - s.t, SOUTH: s.b - p.y };
  return Object.keys(far).reduce((a, b) => (Math.abs(far[b]) < Math.abs(far[a]) ? b : a));
}

/** The first line behind `from` that runs through no box and touches none it would push, because such a box would be stretched instead, looking along `axis` (`sign` 1) or against it (-1). */
function gap(places, leaves, axis, from, sign) {
  const spans = leaves.map(id => [places.get(id)[axis], places.get(id)[axis] + places.get(id)[SIZE[axis]]]);
  return [from, ...spans.map(([a, b]) => (sign > 0 ? b : a)).filter(v => (v - from) * sign > 0).sort((a, b) => (a - b) * sign)].find(v => spans.every(([a, b]) => (sign > 0 ? v < a - 0.5 || v >= b - 0.5 : v <= a + 0.5 || v > b + 0.5)));
}

/**
 * Every arrangement that works. `content` is the opened frame with what is in it and the lines from its border inwards,
 * and `back` how much of its growth goes to the left and to the top: { x, y }.
 */
export function rooms(old, graph, opened, content, back) {
  const was = old.places.get(opened), frame = content.places.get(opened), items = all(graph.items), within = new Set(all([items.find(i => i.id === opened)]).map(i => i.id));
  const box = { x: was.x - back.x, y: was.y - back.y, width: frame.width, height: frame.height }, s = sides(was), n = sides(box);
  const leaves = items.filter(i => !i.items && !within.has(i.id)).map(i => i.id), around = items.filter(i => i.items && i.id !== opened && all([i]).some(k => k.id === opened)).map(i => i.id);
  const pushes = [['x', s.r, n.r - s.r, 1], ['y', s.b, n.b - s.b, 1], ['x', s.l, back.x, -1], ['y', s.t, back.y, -1]]
    .filter(([, , by]) => by > 0).map(([axis, from, by, sign]) => ({ axis, by: by * sign, sign, at: gap(old.places, leaves, axis, from, sign) })).filter(p => p.at !== undefined);

  return Array.from({ length: 1 << pushes.length }, (_, choice) => pushes.filter((_, i) => choice >> i & 1)).flatMap(used => {
    const at = (axis, v) => used.reduce((sum, p) => (p.axis === axis && (v - p.at) * p.sign > 0.5 ? sum + p.by : sum), v), move = p => ({ x: at('x', p.x), y: at('y', p.y) });
    const put = p => ({ ...p, x: p.x - frame.x + box.x, y: p.y - frame.y + box.y }), places = new Map(), routes = new Map();
    for (const [id, p] of old.places) { const a = move(p), b = move({ x: p.x + p.width, y: p.y + p.height }); places.set(id, { ...a, width: b.x - a.x, height: b.y - a.y }); }
    for (const [id, p] of content.places) places.set(id, put(p));
    for (const a of graph.arrows) {
      const before = old.routes.get(a.id), c = content.routes.get(a.id), inner = c && { points: c.points.map(put), label: c.label && put(c.label) };
      if (!before) { routes.set(a.id, inner); continue; }
      const starts = within.has(a.from), points = before.points.map(move);
      if (starts || within.has(a.to)) { // from here on from the opened box outwards
        if (!starts) { points.reverse(); inner?.points.reverse(); }
        const end = starts ? before.points[0] : before.points.at(-1), [axis, border, sign] = { WEST: ['x', n.l, -1], EAST: ['x', n.r, 1], NORTH: ['y', n.t, -1], SOUTH: ['y', n.b, 1] }[touching(was, end)], other = axis === 'x' ? 'y' : 'x';
        if ((points[1][axis] - border) * sign < TIP || points.length === 2 && points[1][other] !== end[other]) return []; // no room for a tip, or a straight line whose other end moved aside
        points[0] = { ...end, [axis]: border };
        points[1] = { ...points[1], [other]: end[other] };
        if (inner) points.unshift(...inner.points.slice(0, -1));
        if (!starts) points.reverse();
      }
      routes.set(a.id, { points: tidy(points), label: before.label && move(before.label) });
    }
    if (around.some(id => { const f = sides(places.get(id)); return n.l < f.l + 16 || n.t < f.t + 40 || n.r > f.r - 16 || n.b > f.b - 16; })) return [];
    if (items.some(i => !within.has(i.id) && !around.includes(i.id) && meets(n, sides(places.get(i.id)), 16))) return [];
    const troubles = inspector(graph, old.narrow, places, routes);
    return graph.arrows.some(a => { const t = troubles(a, routes.get(a.id)); return t.through || t.text || t.short; }) ? [] : [{ places, routes }];
  });
}
