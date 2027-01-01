/* Parts of a level that no arrow connects. MSAGL would put them all into one row, so each gets its own layout, and they fill rows like words. */
import { layers } from './layers.mjs';

const APART = 28;

/** Like `layers`, plus `loose`: whether there are several parts. `room`: how wide the page is. */
export function pieces(nodes, arrows, labelSide, right, room) {
  const part = new Map(nodes.map(n => [n.id, [n.id]]));
  for (const { from, to } of arrows) if (part.get(from) !== part.get(to)) { const all = [...part.get(from), ...part.get(to)]; for (const id of all) part.set(id, all); }
  const parts = [...new Set(part.values())];
  if (parts.length < 2 || nodes.some(n => n.border)) return layers(nodes, arrows, labelSide);

  const whole = { nodes: new Map(), labels: new Map(), ports: new Map(), stops: [], cost: 0, v: 0, loose: true };
  let x = 0, y = 0, tall = 0;
  for (const ids of parts) {
    const mine = nodes.filter(n => ids.includes(n.id)), l = layers(mine, arrows.filter(a => ids.includes(a.from)), labelSide), rects = mine.map(n => ({ low: l.nodes.get(n.id).u, size: n.u }));
    for (const { u, side, size } of l.labels.values()) rects.push({ low: side < 0 ? u - size : u, size });
    const low = Math.min(...rects.map(r => r.low), ...l.stops), wide = Math.max(...rects.map(r => r.low + r.size), ...l.stops) - low, [w, h] = right ? [l.v, wide] : [wide, l.v];
    if (x && x + w > room) { x = 0; y += tall + APART; tall = 0; }
    const at = right ? { u: y - low, v: x } : { u: x - low, v: y }, move = p => ({ ...p, u: p.u + at.u, v: p.v + at.v });
    for (const kind of ['nodes', 'labels']) for (const [id, p] of l[kind]) whole[kind].set(id, move(p));
    for (const [id, p] of l.ports) whole.ports.set(id, Object.fromEntries(Object.entries(p).map(([k, u]) => [k, u + at.u])));
    whole.stops.push(...l.stops.map(u => u + at.u));
    whole.cost += l.cost;
    whole.v = Math.max(whole.v, at.v + l.v);
    x += w + APART; tall = Math.max(tall, h);
  }
  return whole;
}
