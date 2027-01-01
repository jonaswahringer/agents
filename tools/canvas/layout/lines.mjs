/* What is wrong with the lines of an arrangement, and how to make them straighter.
   ELK spreads the ends of arrows evenly over a side, which leaves small steps in lines that could be straight.
   Here a piece of a line slides sideways until it is level with the piece after the step, if nothing is in the way. */
const GAP = 12; // between lines, so that two tips fit side by side
const NEAR = 8; // from a line to a box, and between two labels
const CLEAR = 4; // from a line to a label
export const TIP = 12; // what the tip of an arrow needs
const CORNER = 12; // from the end of an arrow to the corner of its box

export const sides = ({ x, y, width, height }) => ({ l: x, t: y, r: x + width, b: y + height });
const box = (p, q) => ({ l: Math.min(p.x, q.x), t: Math.min(p.y, q.y), r: Math.max(p.x, q.x), b: Math.max(p.y, q.y) });
export const meets = (a, b, by = 0) => a.l < b.r + by && b.l < a.r + by && a.t < b.b + by && b.t < a.b + by;
const pieces = points => points.slice(1).map((p, i) => ({ ...box(points[i], p), upright: p.x === points[i].x }));
/** Without doubled points and points in the middle of a straight line. */
export const tidy = points => points.filter((p, i) => !i || p.x !== points[i - 1].x || p.y !== points[i - 1].y)
  .filter((p, i, all) => !i || i === all.length - 1 || !(['x', 'y'].some(c => all[i - 1][c] === p[c] && p[c] === all[i + 1][c])));
const crosses = (a, b) => a.upright !== b.upright && meets(a, b, -0.5);
const along = (a, b, gap = GAP) => a.upright === b.upright && meets(a, b, gap - 0.5);
const edges = r => [{ ...r, r: r.l, upright: true }, { ...r, l: r.r, upright: true }, { ...r, b: r.t, upright: false }, { ...r, t: r.b, upright: false }];

/** Takes out steps of less than two pixels, which come from rounding and look like a mistake. */
export function straighten([first, ...others]) {
  const points = [first];
  for (const p of others) {
    const last = points.at(-1);
    points.push({ x: Math.abs(p.x - last.x) < 2 ? last.x : p.x, y: Math.abs(p.y - last.y) < 2 ? last.y : p.y });
  }
  return points;
}

export const all = items => items.flatMap(i => [i, ...(i.items ? all(i.items) : [])]);

/** Returns a function that counts by kind what is wrong with a line. `routes` may change in between. */
export function inspector(graph, narrow, places, routes) {
  const { arrows } = graph, labelOf = (a, at) => sides({ ...at, ...a.label });
  const items = all(graph.items).map(i => {
    const place = sides(places.get(i.id)), { words = [], padding } = i.size(narrow), t = place.t + 8;
    return { id: i.id, place, inside: new Set(all([i]).map(k => k.id)), titles: i.items && words.map(([from, to]) => ({ l: place.l + from - 4, t, r: place.l + to + 4, b: place.t + padding.top - 10 })) };
  });
  return (a, { points, label }) => {
    const mine = pieces(points), text = label && labelOf(a, label), n = { through: 0, near: 0, title: 0, crossing: 0, text: 0, short: [mine[0], mine.at(-1)].filter(p => p.r - p.l + p.b - p.t < TIP).length };
    const hits = (rect, by) => mine.filter(p => meets(p, rect, by)).length;
    if (text) { n.near += hits(text, CLEAR); if (hits(text, 0) || !hits(text, 12)) n.text++; }
    for (const i of items) {
      const { place } = i, border = i.titles ? edges(place) : [], own = i.inside.has(a.from) || i.inside.has(a.to);
      if (!i.titles) { n.through += hits(place, own ? -2 : 0); n.near += own ? 0 : hits(place, NEAR); }
      else { n.through += own ? 0 : hits(place, 0); for (const t of i.titles) n.title += hits(t, 0); n.near += mine.filter(p => border.some(b => along(p, b))).length; }
      if (text && (i.titles ? [...border, ...i.titles] : [place]).some(r => meets(text, r))) n.text++;
    }
    for (const b of arrows) if (b !== a) {
      const other = routes.get(b.id), theirs = pieces(other.points), words = other.label && labelOf(b, other.label);
      for (const p of mine) for (const q of theirs) { n.crossing += crosses(p, q); n.near += along(p, q); n.through += along(p, q, 4); }
      if (words) { n.near += hits(words, CLEAR); n.text += hits(words, 0) + (text && meets(text, words, NEAR) ? 1 : 0); }
      if (text) for (const p of theirs) { n.near += meets(p, text, CLEAR); n.text += meets(p, text); }
    }
    return n;
  };
}

/** Changes `routes`, and says how many crossings and bends are left, and how often a line runs through a title. */
export function slide(graph, narrow, places, routes) {
  const { arrows } = graph, troubles = inspector(graph, narrow, places, routes), cut = new Map(all(graph.items).map(i => [i.id, i.inset ?? 0]));
  const worse = (now, before) => Object.keys(now).some(k => now[k] > before[k]);

  /** The end of an arrow has to stay away from the corners of its box. */
  const holds = (id, p, axis) => {
    const place = places.get(id), from = place[axis], size = axis === 'x' ? place.width : place.height, edge = axis === 'x' ? CORNER + cut.get(id) : CORNER;
    return p[axis] >= from + edge && p[axis] <= from + size - edge;
  };

  /** The line with piece `i` level with piece `other`, two bends less. */
  function level(a, { points, label }, i, other) {
    const axis = points[i].x === points[i + 1].x ? 'x' : 'y', to = points[other][axis], by = to - points[i][axis];
    const moved = points.map((p, k) => (k === i || k === i + 1 ? { ...p, [axis]: to } : p));
    if (i === 0 && !holds(a.from, moved[0], axis) || i + 2 === points.length && !holds(a.to, moved.at(-1), axis)) return null;
    const old = box(points[i], points[i + 1]), t = label && sides({ ...label, ...a.label }); // the text goes with the piece it stands next to
    const beside = t && meets(old, t, 14) && (axis === 'x' ? t.b >= old.t && t.t <= old.b : t.r >= old.l && t.l <= old.r);
    return { points: tidy(moved), label: beside ? { ...label, [axis]: label[axis] + by } : label };
  }

  // Lines put together from two parts can be off by a rounding error, and would be taken for upright.
  for (const [id, r] of routes) routes.set(id, { ...r, points: tidy(straighten(r.points)) });
  for (let again = true; again;) {
    again = false;
    for (const a of arrows) {
      const now = routes.get(a.id), { points } = now, steps = [];
      for (let i = 0; i + 3 < points.length; i++) {
        const [p, q, r, s] = points.slice(i, i + 4);
        if ((q.x - p.x) * (s.x - r.x) + (q.y - p.y) * (s.y - r.y) <= 0) continue; // it turns back, so there is no step
        const size = Math.abs(q.x - r.x) + Math.abs(q.y - r.y);
        steps.push([i, i + 2, size], [i + 2, i, size]);
      }
      const before = troubles(a, now);
      for (const [i, other] of steps.sort((p, q) => p[2] - q[2])) {
        const better = level(a, now, i, other);
        if (better && better.points.length < points.length && !worse(troubles(a, better), before)) { routes.set(a.id, better); again = true; break; }
      }
    }
  }
  const lines = arrows.map(a => pieces(routes.get(a.id).points));
  return { titles: arrows.reduce((n, a) => n + troubles(a, routes.get(a.id)).title, 0), bends: lines.reduce((n, l) => n + l.length - 1, 0), crossings: lines.reduce((n, l, i) => n + lines.slice(i + 1).reduce((m, k) => m + l.reduce((c, p) => c + k.filter(q => crosses(p, q)).length, 0), 0), 0) };
}
