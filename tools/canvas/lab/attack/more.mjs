/* Second, independent look at a drawing: what the bench does not see. */
import { all } from '../graphs.mjs';
import { ACTIONS } from '../../kit/shapes.mjs';
const S = ({ x, y, width, height }) => ({ l: x, t: y, r: x + width, b: y + height });
const segs = ps => ps.slice(1).map((p, i) => [ps[i], p]).filter(([a, b]) => Math.hypot(a.x - b.x, a.y - b.y) > 0.01);
const R = ([p, q]) => ({ l: Math.min(p.x, q.x), t: Math.min(p.y, q.y), r: Math.max(p.x, q.x), b: Math.max(p.y, q.y), up: Math.abs(p.x - q.x) < Math.abs(p.y - q.y), len: Math.hypot(p.x - q.x, p.y - q.y) });
const gap = (a, b) => Math.hypot(Math.max(0, a.l - b.r, b.l - a.r), Math.max(0, a.t - b.b, b.t - a.b));
const lap = (a, b, up) => (up ? Math.min(a.b, b.b) - Math.max(a.t, b.t) : Math.min(a.r, b.r) - Math.max(a.l, b.l));
const polyDist = (p, c) => { const s = S(c), m = (s.t + s.b) / 2, k = [[s.l, m], [s.l + 16, s.t], [s.r - 16, s.t], [s.r, m], [s.r - 16, s.b], [s.l + 16, s.b]];
  return Math.min(...k.map(([x1, y1], i) => { const [x2, y2] = k[(i + 1) % 6], L = (x2 - x1) ** 2 + (y2 - y1) ** 2, t = Math.max(0, Math.min(1, ((p.x - x1) * (x2 - x1) + (p.y - y1) * (y2 - y1)) / L)); return Math.hypot(p.x - x1 - t * (x2 - x1), p.y - y1 - t * (y2 - y1)); })); };
export const KEYS = ['linesClose', 'lineNearBox', 'lineOnBorder', 'labelNearLine', 'labelNearBox', 'labelAmbiguous', 'tipsClose', 'tipNearCorner', 'tipsCramped', 'choiceGap', 'wrongSideOfFrame', 'leavesFrame', 'selfTouch', 'touches', 'boxesTight', 'frameTooBig', 'pageTooBig'];
export function more(graph, L) {
  const items = all(graph.items), by = new Map(items.map(i => [i.id, i])), up = new Map(); (function w(l, a) { for (const i of l) { up.set(i.id, a); if (i.items) w(i.items, [...a, i.id]); } })(graph.items, []);
  const n = Object.fromEntries(KEYS.map(k => [k, 0])), say = [], hit = (k, t) => { n[k]++; say.push(`${k}: ${t}`); };
  const P = id => S(L.places.get(id)), A = graph.arrows.map(a => ({ a, name: `${a.from}→${a.to}#${a.id}`, pts: L.routes.get(a.id).points, s: segs(L.routes.get(a.id).points).map(R), lab: a.label && L.routes.get(a.id).label && (p => ({ l: p.x + 2, t: p.y + 2, r: p.x + a.label.width - 2, b: p.y + a.label.height - 2 }))(L.routes.get(a.id).label) }));
  const ends = [];
  for (const x of A) {
    const { a, name, s, pts } = x;
    for (const i of items) {
      const b = P(i.id);
      if (!i.items && i.id !== a.from && i.id !== a.to && s.some(q => gap(q, b) < 5)) hit('lineNearBox', `${name} at ${i.id}`);
      if (i.items && s.some(q => q.up ? [b.l, b.r].some(v => Math.abs(q.l - v) < 4 && lap(q, b, true) > 12) : [b.t, b.b].some(v => Math.abs(q.t - v) < 4 && lap(q, b, false) > 12))) hit('lineOnBorder', `${name} along ${i.id}`);
      if (i.items) { const inF = e => e === i.id || up.get(e).includes(i.id), f = inF(a.from), t = inF(a.to);
        const inside = s.reduce((m, q) => m + (q.up ? (q.l > b.l + 1 && q.l < b.r - 1 ? Math.max(0, lap(q, { t: b.t + 1, b: b.b - 1 }, true)) : 0) : (q.t > b.t + 1 && q.t < b.b - 1 ? Math.max(0, lap(q, { l: b.l + 1, r: b.r - 1 }, false)) : 0)), 0), total = s.reduce((m, q) => m + q.len, 0);
        if (((a.from === i.id && !t) || (a.to === i.id && !f)) && inside > 2) hit('wrongSideOfFrame', `${name} runs ${Math.round(inside)} inside ${i.id}`);
        if (f && t && a.from !== a.to && !(a.from === i.id && a.to === i.id) && total - inside > 4) hit('leavesFrame', `${name} is ${Math.round(total - inside)} outside ${i.id}`); }
      if (x.lab && !i.items && gap(x.lab, b) < 2) hit('labelNearBox', `${name} label at ${i.id}`);
    }
    const two = ACTIONS[a.action]?.back;
    if (two && s.length === 1 && s[0].len < 26) hit('tipsCramped', `${name} ${Math.round(s[0].len)}`);
    for (const [id, p, q, tip] of [[a.from, pts[0], pts[1], two], [a.to, pts.at(-1), pts.at(-2), true]]) {
      const b = P(id), d = { l: Math.abs(p.x - b.l), r: Math.abs(p.x - b.r), t: Math.abs(p.y - b.t), b: Math.abs(p.y - b.b) }, side = Object.keys(d).reduce((u, v) => (d[v] < d[u] ? v : u)), along = 'lr'.includes(side) ? p.y : p.x, [lo, hi] = 'lr'.includes(side) ? [b.t, b.b] : [b.l, b.r];
      ends.push({ id, side, along, name, tip });
      if (by.get(id).node.typeName === 'Choice') { if (polyDist(p, L.places.get(id)) > 3) hit('choiceGap', `${name} ${polyDist(p, L.places.get(id)).toFixed(0)} px from ${id}`); }
      else if (Math.min(along - lo, hi - along) < 8) hit('tipNearCorner', `${name} at ${id} ${Math.min(along - lo, hi - along).toFixed(0)}`);
    }
    for (let i = 0; i < s.length; i++) for (let j = i + 2; j < s.length; j++) if (gap(s[i], s[j]) < 4) { hit('selfTouch', name); i = s.length; break; }
    if (x.lab) { const own = Math.min(...s.map(q => gap(q, x.lab)));
      for (const y of A) if (y !== x) { const o = Math.min(...y.s.map(q => gap(q, x.lab))); if (o < 2.5) hit('labelNearLine', `${name} label at ${y.name}`); if (o < own - 1) hit('labelAmbiguous', `${name} label ${own.toFixed(0)} from its own, ${o.toFixed(0)} from ${y.name}`); } }
  }
  for (let i = 0; i < A.length; i++) for (let j = i + 1; j < A.length; j++) {
    let close = 0, touch = 0;
    for (const p of A[i].s) for (const q of A[j].s) { if (p.up === q.up) { const d = p.up ? Math.abs(p.l - q.l) : Math.abs(p.t - q.t), l = lap(p, q, p.up); if (d < 7 && l > 12) close++; }
      else { const [v, h] = p.up ? [p, q] : [q, p], x = v.l, y = h.t; if (x >= h.l - 1 && x <= h.r + 1 && y >= v.t - 1 && y <= v.b + 1 && (Math.min(Math.abs(x - h.l), Math.abs(x - h.r)) <= 1 || Math.min(Math.abs(y - v.t), Math.abs(y - v.b)) <= 1)) touch++; } }
    if (close) hit('linesClose', `${A[i].name} and ${A[j].name}`); if (touch) hit('touches', `${A[i].name} and ${A[j].name}`);
  }
  for (let i = 0; i < ends.length; i++) for (let j = i + 1; j < ends.length; j++) { const p = ends[i], q = ends[j]; if (p.id === q.id && p.side === q.side && p.name !== q.name && (p.tip || q.tip) && Math.abs(p.along - q.along) < 6) hit('tipsClose', `${p.name} and ${q.name} at ${p.id} ${Math.abs(p.along - q.along).toFixed(0)}`); }
  for (let i = 0; i < items.length; i++) for (let j = i + 1; j < items.length; j++) { const a = items[i], b = items[j]; if (up.get(a.id).includes(b.id) || up.get(b.id).includes(a.id)) continue; const g = gap(P(a.id), P(b.id)); if (g < 8) hit('boxesTight', `${a.id} ${b.id} ${g.toFixed(0)}`); }
  const hull = (ids, arrows) => { const r = [...ids.map(P), ...arrows.flatMap(x => [...x.s, ...(x.lab ? [x.lab] : [])])]; return { l: Math.min(...r.map(q => q.l)), t: Math.min(...r.map(q => q.t)), r: Math.max(...r.map(q => q.r)), b: Math.max(...r.map(q => q.b)) }; };
  for (const f of items.filter(i => i.items)) { const inn = new Set(all(f.items).map(i => i.id)), h = hull([...inn], A.filter(x => inn.has(x.a.from) && inn.has(x.a.to))), b = P(f.id), t = f.size(L.narrow).width; const spareX = Math.min((b.r - b.l) - (h.r - h.l), (b.r - b.l) - t), spareY = (b.b - b.t) - (h.b - h.t) - 56; if (spareX > 150 || spareY > 100) hit('frameTooBig', `${f.id} spare ${Math.round(spareX)}x${Math.round(spareY)}`); }
  const h = hull(items.map(i => i.id), A); if (L.width - h.r + h.l > 60 || L.height - h.b + h.t > 60) hit('pageTooBig', `${L.width}x${L.height}`);
  return { n, say };
}
