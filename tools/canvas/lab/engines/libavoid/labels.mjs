/* Puts every label beside its finished line. The router left room at the place the label had, so most only slide a few pixels. */
import { all, boxOf, distance, hits, sidesOf } from './geometry.mjs';
const GAP = 6, FAR = 13;

/** Returns the labels, and how bad the drawing is: what must not be (100 each), crossings, bends and lines under a title. */
export function settle(graph, { places, labels }, lines, narrow) {
  const items = all(graph.items), boxes = items.filter(i => !i.items).map(i => places.get(i.id));
  const edges = items.filter(i => i.items).flatMap(i => {
    const p = places.get(i.id);
    return [...sidesOf(p), { x: p.x + 12, y: p.y + 12, width: i.size(narrow).width - 24, height: 18 }];
  });
  const segments = new Map([...lines].map(([id, points]) => [id, points.slice(1).map((p, i) => boxOf(points[i], p))]));
  let wrong = 0;
  const done = new Map(), strokes = [...segments.values()].flat();
  const bad = (l, id) => boxes.reduce((n, b) => n + hits(l, b, 2) * 3, 0) + edges.reduce((n, e) => n + hits(l, e), 0) + strokes.reduce((n, s) => n + hits(l, s, 1) * 2, 0)
    + [...done].reduce((n, [other, o]) => n + (other !== id && hits(l, o)) * 3, 0) + [...labels].reduce((n, [other, o]) => n + (other !== id && !done.has(other) && hits(l, o)), 0);
  for (const { id } of graph.arrows) {
    const l = labels.get(id);
    if (!l) continue;
    const { width, height } = l, tries = [], own = segments.get(id);
    if (Math.min(...own.map(s => distance(l, s))) <= FAR) tries.push({ x: l.x, y: l.y });
    for (const s of own) {
      const upright = s.width < 1, [p, along, size, cross, c, thick] = upright ? ['y', s.height, height, 'x', s.x, width] : ['x', s.width, width, 'y', s.y, height];
      const lo = s[p] + Math.min(0, (along - size) / 2), hi = s[p] + Math.max(0, along - size) + Math.min(0, (along - size) / 2);
      const stops = new Set([Math.max(lo, Math.min(hi, l[p])), (lo + hi) / 2]);
      for (let v = lo; v <= hi; v += 12) stops.add(v);
      for (const v of stops) for (const u of [c - thick - GAP, c + GAP]) tries.push(upright ? { x: u, y: v } : { x: v, y: u });
    }
    let best, least = Infinity;
    for (const t of tries) {
      const cost = bad({ ...t, width, height }, id) * 1000 + Math.hypot(t.x - l.x, t.y - l.y);
      if (cost < least) { least = cost; best = t; }
    }
    if (least >= 1000) wrong++;
    done.set(id, { ...best, width, height });
  }
  return { labels: done, worth: wrong * 100 + judge([...segments.values()], edges.filter((_, i) => i % 5 === 4)) };
}

function judge(lines, titles) {
  let worth = 0;
  lines.forEach((line, i) => {
    if (line.some(s => Math.min(s.width, s.height) > 0.6)) worth += 100;
    worth += line.length - 1 + line.reduce((n, s) => n + (s.width + s.height) / 600, 0);
    if (Math.min(...[line[0], line.at(-1)].map(s => s.width + s.height)) < 10) worth += 100;
    for (const t of titles) for (const s of line) if (hits(s, t)) worth += s.height < 1 ? 4 : 1;
    for (const other of lines.slice(i + 1)) {
      let same = 0, close = 0;
      for (const a of line) for (const b of other) {
        if ((a.width < 1) !== (b.width < 1)) worth += hits(a, b, -0.5) ? 3 : 0;
        else {
          const upright = a.width < 1, apart = upright ? Math.abs(a.x - b.x) : Math.abs(a.y - b.y);
          const along = upright ? Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y) : Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x);
          if (along > 0 && apart < 12) { if (apart < 5) same += along; else close = 2; }
        }
      }
      worth += close;
      if (same > 11) worth += 100;
    }
  });
  return worth;
}
