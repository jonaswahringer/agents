/* Opens a box without arranging the rest again: what is behind it or beside it moves away by as much as the box grows, and lines get longer. */
import { all, inspector, meets, sides, tidy, TIP } from './lines.mjs';

const SIZE = { x: 'width', y: 'height' };

/** The name an arrow had before the box opened, if it was there. */
export const nameBefore = (arrow, { routes }) => [arrow.id, arrow.continues].find(id => routes.has(id));

/** Where an arrow touches the box: the side, as ELK calls it, and the point. */
export function touching(place, p) {
  const s = sides(place), far = { WEST: p.x - s.l, EAST: s.r - p.x, NORTH: p.y - s.t, SOUTH: s.b - p.y };
  return Object.keys(far).reduce((a, b) => (Math.abs(far[b]) < Math.abs(far[a]) ? b : a));
}

/** The first line behind `from` that runs through no box, looking along `axis` (`sign` 1) or against it (-1). It touches no box behind it either: only the far edge of that one would move. */
function gap(places, leaves, axis, from, sign) {
  const spans = leaves.map(id => [places.get(id)[axis], places.get(id)[axis] + places.get(id)[SIZE[axis]]]);
  return [from, ...spans.map(([a, b]) => (sign > 0 ? b : a)).filter(v => (v - from) * sign > 0).sort((a, b) => (a - b) * sign)].find(v => spans.every(([a, b]) => (sign > 0 ? v < a - 0.5 || v >= b - 0.5 : v <= a + 0.5 || v > b + 0.5)));
}

/**
 * Every arrangement that works. `before` is the graph when the box was closed, and `old` how it was arranged. `content` is the opened frame with what is in it and the lines from its border inwards,
 * `back` how much of its growth goes to the left and to the top: { x, y },
 * and `aside` which arrows come in somewhere else than before: where from its left edge, and how far before the border they step aside: { x, before }.
 */
export function rooms({ graph: before, arrangement: old }, graph, opened, content, back, aside = new Map()) {
  const closed = old.places.get(opened), frame = content.places.get(opened), items = all(graph.items), within = new Set(all([items.find(i => i.id === opened)]).map(i => i.id));
  const box = { x: closed.x - back.x, y: closed.y - back.y, width: frame.width, height: frame.height }, s = sides(closed), n = sides(box);
  const leaves = items.filter(i => !i.items && !within.has(i.id)).map(i => i.id), around = items.filter(i => i.items && i.id !== opened && all([i]).some(k => k.id === opened));
  const labels = new Map(before.arrows.map(a => [a.id, a.label]));
  const pushes = [['x', s.r, n.r - s.r, 1], ['y', s.b, n.b - s.b, 1], ['x', s.l, back.x, -1], ['y', s.t, back.y, -1]]
    .filter(([, , by]) => by > 0).map(([axis, from, by, sign]) => ({ axis, by: by * sign, sign, at: gap(old.places, leaves, axis, from, sign) })).filter(p => p.at !== undefined);

  return Array.from({ length: 1 << pushes.length }, (_, choice) => pushes.filter((_, i) => choice >> i & 1)).flatMap(used => {
    const at = (axis, v) => used.reduce((sum, p) => (p.axis === axis && (v - p.at) * p.sign > 0.5 ? sum + p.by : sum), v), move = p => ({ x: at('x', p.x), y: at('y', p.y) });
    const put = p => ({ ...p, x: p.x - frame.x + box.x, y: p.y - frame.y + box.y }), places = new Map(), routes = new Map();
    for (const [id, p] of old.places) { const a = move(p), b = move({ x: p.x + p.width, y: p.y + p.height }); places.set(id, { ...a, width: b.x - a.x, height: b.y - a.y }); }
    for (const [id, p] of content.places) places.set(id, put(p));
    for (const a of graph.arrows) {
      const was = nameBefore(a, old), known = old.routes.get(was), c = content.routes.get(a.id), inner = c && { points: c.points.map(put), label: c.label && put(c.label) };
      if (!known) { routes.set(a.id, inner); continue; }
      if (!a.label !== !known.label) return [];
      const starts = within.has(a.from), points = known.points.map(move);
      if (starts || within.has(a.to)) { // from here on from the opened box outwards
        if (!starts) { points.reverse(); inner?.points.reverse(); }
        const end = starts ? known.points[0] : known.points.at(-1), [axis, border, sign] = { WEST: ['x', n.l, -1], EAST: ['x', n.r, 1], NORTH: ['y', n.t, -1], SOUTH: ['y', n.b, 1] }[touching(closed, end)], other = axis === 'x' ? 'y' : 'x';
        if ((points[1][axis] - border) * sign < TIP || points.length === 2 && points[1][other] !== end[other]) return []; // no room for a tip, or a straight line whose other end moved aside
        points[0] = { ...end, [axis]: border };
        points[1] = { ...points[1], [other]: end[other] };
        const step = aside.get(a.id);
        if (step) {
          const y = border - step.before, x = box.x + step.x;
          if (y - points[1].y < TIP) return [];
          points.splice(0, 1, { x, y: border }, { x, y }, { x: end.x, y });
        }
        if (inner) points.unshift(...inner.points.slice(0, -1));
        if (!starts) points.reverse();
      }
      routes.set(a.id, { points: tidy(points), label: known.label && move(known.label), wider: known.label ? a.label.width - labels.get(was).width : 0 });
    }
    if (around.some(i => { const f = sides(places.get(i.id)), { padding } = i.size(old.narrow); return n.l < f.l + padding.left || n.t < f.t + padding.top || n.r > f.r - padding.right || n.b > f.b - padding.bottom; })) return [];
    if (items.some(i => !within.has(i.id) && !around.includes(i) && meets(n, sides(places.get(i.id)), 16))) return [];
    const troubles = inspector(graph, old.narrow, places, routes);
    const wrong = (a, route) => { const t = troubles(a, route); return t.through || t.text || t.short; };
    for (const a of graph.arrows) { // an arrow that goes on inside may say something longer, which needs room to one side
      const { wider, ...route } = routes.get(a.id);
      const choices = wider ? [0, wider, wider / 2].map(by => ({ ...route, label: { ...route.label, x: route.label.x - by } })) : [route];
      routes.set(a.id, choices.find(r => !wrong(a, r)) ?? choices[0]);
    }
    return graph.arrows.some(a => wrong(a, routes.get(a.id))) ? [] : [{ places, routes }];
  });
}
