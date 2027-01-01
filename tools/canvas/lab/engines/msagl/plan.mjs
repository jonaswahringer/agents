/* Where boxes and labels go: level by level, a frame before what is around it. */
import { backward } from '../../common.mjs';
import { BY } from './layers.mjs';
import { pieces } from './pieces.mjs';

const TITLE = 40, SIDE = 16, ROUNDS = 20;
export const LOOP = 14;
export const ROOT = '';
export const portOf = (arrow, item, side) => `${arrow} ${item} ${side}`;

/**
 * Cuts each arrow into legs, one for every level it goes through. `from` and `to` are items of that level, or null for the border of its frame.
 * Arrows that would turn a level around are turned.
 */
export function cut(graph) {
  const above = new Map(), levels = new Map([[ROOT, []]]), legs = [];
  (function walk(items, path) { for (const i of items) { above.set(i.id, path); if (i.items) { levels.set(i.id, []); walk(i.items, [...path, i.id]); } } })(graph.items, [ROOT]);
  for (const arrow of graph.arrows) if (arrow.from !== arrow.to) {
    const from = [...above.get(arrow.from), arrow.from], to = [...above.get(arrow.to), arrow.to];
    let depth = 0;
    while (depth + 1 < Math.min(from.length, to.length) && from[depth + 1] === to[depth + 1]) depth++;
    levels.get(from[depth]).push({ arrow, from: from.slice(depth + 1), to: to.slice(depth + 1) });
  }
  for (const [level, ends] of levels) {
    const back = backward(ends.filter(e => e.from.length && e.to.length).map(e => ({ id: e.arrow.id, from: e.from[0], to: e.to[0] })));
    for (const { arrow, ...e } of ends) {
      const turned = back.has(arrow.id), [from, to] = turned ? [e.to, e.from] : [e.from, e.to];
      legs.push(...from.slice(1).map((item, i) => ({ arrow, level: from[i], from: item, to: null })).reverse(), { arrow, level, from: from[0] ?? null, to: to[0] ?? null, label: arrow.label, turned }, ...to.slice(1).map((item, i) => ({ arrow, level: to[i], from: null, to: item })));
    }
  }
  return legs;
}

/**
 * Gives a function that lays out a level with everything in it: where things go, in `u` (across the arrows) and `v` (along them),
 * from the corner of the level: { u, v, places, labels, ports }.
 */
function planner(graph, legs, right, narrow, room) {
  const uv = ({ width, height }) => (right ? { u: height, v: width } : { u: width, v: height });
  const pad = right ? { u0: TITLE, u1: SIDE, v0: SIDE, v1: SIDE } : { u0: SIDE, u1: SIDE, v0: TITLE, v1: SIDE };
  const labelSide = (start, end) => (right ? ((start || end) > 0 ? 1 : -1) : ((start || end) < 0 ? -1 : 1));

  /** `before`: where arrows arrived at the borders of the frames the last time. */
  return function level(items, id, least, before, depth = 0) {
    const inner = new Map(), mine = legs.filter(l => l.level === id);
    const nodes = items.map(({ id, size, items }) => {
      if (!items) {
        const own = uv(size(narrow)), loops = graph.arrows.filter(a => a.from === id && a.to === id), loop = Math.max(0, ...loops.map(a => LOOP + (a.label ? 6 + uv(a.label).u : 0)));
        return { id, u: own.u + loop, v: own.v, loop };
      }
      const l = level(items, id, uv({ width: size(narrow).width, height: 0 }), before, depth + 1);
      inner.set(id, l);
      const side = s => new Map(legs.flatMap(({ arrow }) => { const p = l.ports.get(portOf(arrow.id, id, s)); return p === undefined ? [] : [[arrow.id, p]]; }));
      return { id, u: l.u, v: l.v, top: side('top'), bottom: side('bottom') };
    });
    const arrows = mine.map(({ arrow, from, to, label }) => {
      const border = side => { const key = portOf(arrow.id, id, side); nodes.push({ id: key, u: 1, v: 0, border: side, key: before?.get(key) ?? (before && 0) }); return key; };
      return { id: arrow.id, from: from ?? border('top'), to: to ?? border('bottom'), label: label ? uv(label) : null };
    });
    const l = pieces(nodes, arrows, labelSide, right, room - 2 * SIDE * depth), rects = [...l.stops.map(u => ({ u, v: 0, du: 0, dv: 0 }))], result = { loose: !!l.loose, cost: l.cost, places: new Map(), labels: new Map(), ports: new Map(), arrivals: new Map() };
    for (const n of nodes) if (!n.border) rects.push({ id: n.id, ...l.nodes.get(n.id), du: n.u, dv: n.v, loop: n.loop });
    for (const { id, label } of arrows) if (label) { const { u, v, side } = l.labels.get(id); rects.push({ u: side < 0 ? u - label.u - BY : u - BY, v, du: label.u + 2 * BY, dv: label.v }); }

    const p = id === ROOT ? { u0: 0, u1: 0, v0: 0, v1: 0 } : pad, solid = rects.filter(r => r.dv), low = k => Math.min(...solid.map(r => r[k])), high = k => Math.max(...solid.map(r => r[k] + r[`d${k}`]));
    const at = { u: p.u0 - Math.min(low('u'), ...l.stops), v: Math.max(0, p.v0 - low('v')) };
    result.u = Math.max(Math.max(high('u'), ...l.stops) + p.u1 + at.u, least?.u ?? 0);
    result.v = Math.max(Math.max(l.v, high('v') + p.v1) + at.v, least?.v ?? 0);

    for (const r of rects) if (r.id) result.places.set(r.id, { u: r.u + at.u, v: r.v + at.v, du: r.du - (r.loop ?? 0), dv: r.dv });
    for (const [arrow, { u, v, side }] of l.labels) result.labels.set(arrow, { u: u + at.u, v: v + at.v, side });
    for (const { arrow: { id: a }, from, to } of mine) {
      const { start, end, next, previous } = l.ports.get(a);
      result.ports.set(from === null ? portOf(a, id, 'top') : portOf(a, from, 'bottom'), start + at.u);
      result.ports.set(to === null ? portOf(a, id, 'bottom') : portOf(a, to, 'top'), end + at.u);
      if (inner.has(from)) result.arrivals.set(portOf(a, from, 'bottom'), next);
      if (inner.has(to)) result.arrivals.set(portOf(a, to, 'top'), previous);
    }
    for (const [item, l] of inner) {
      const { u, v } = result.places.get(item);
      for (const kind of ['places', 'labels']) for (const [k, q] of l[kind]) result[kind].set(k, { ...q, u: q.u + u, v: q.v + v });
      for (const [k, q] of l.ports) result.ports.set(k, q + u);
      for (const [k, q] of l.arrivals) result.arrivals.set(k, q);
      result.cost += l.cost;
      result.loose ||= l.loose;
    }
    return result;
  };
}

/** The whole diagram. Frames are laid out before what is around them, so it takes a few rounds until both agree where their arrows cross the border. */
export function plan(graph, legs, right, narrow, room) {
  const level = planner(graph, legs, right, narrow, room), borders = Map.groupBy(legs.flatMap(({ arrow, level, from, to }) => [...(from === null ? [`${level} top`] : []), ...(to === null ? [`${level} bottom`] : [])].map(border => ({ border, key: portOf(arrow.id, ...border.split(' ')) }))), b => b.border);
  const twisted = (a, b) => [...borders.values()].reduce((n, keys) => n + keys.reduce((n, { key: p }) => n + keys.filter(({ key: q }) => a.get(p) < a.get(q) && b.get(p) > b.get(q)).length, 0), 0);
  const order = keys => [...keys].sort(([, a], [, b]) => a - b).map(([key]) => key).join(), seen = new Set();
  let best = { ...level(graph.items, ROOT), bad: Infinity }, last = best;
  while (last.arrivals.size && seen.size < ROUNDS && best.bad >= 1 && !seen.has(order(last.arrivals))) {
    seen.add(order(last.arrivals));
    const next = level(graph.items, ROOT, undefined, last.arrivals);
    next.bad = next.cost + twisted(last.arrivals, next.arrivals);
    if (next.bad < best.bad) best = next;
    last = next;
  }
  return best;
}

/**
 * The plan of a diagram in which box `id` was opened. What comes after it moves on, and what is beside it moves aside, both by as much as it grew.
 * Everything else stays where it was.
 */
export function open(graph, legs, old, id, right, narrow, room) {
  const box = old.places.get(id), around = new Set(), units = [];
  const frame = (function find(items) { for (const i of items) { const found = i.id === id ? i : i.items && find(i.items); if (found) { if (i.id !== id) around.add(i.id); return found; } } })(graph.items);
  // Arrows cross its border in the order in which they arrived at the box.
  const title = frame.size(narrow).width, inner = planner(graph, legs, right, narrow, room)(frame.items, id, right ? { u: box.du, v: Math.max(title, box.dv) } : { u: Math.max(title, box.du), v: box.dv }, old.ports);
  const grown = { u: inner.u - box.du, v: inner.v - box.dv };

  // Whatever moves as one piece: boxes, frames without the opened box, labels.
  const size = label => (right ? { du: label.height, dv: label.width } : { du: label.width, dv: label.height });
  (function walk(items) { for (const i of items) if (around.has(i.id)) walk(i.items); else if (i.id !== id) units.push({ id: i.id, ...old.places.get(i.id) }); })(graph.items);
  for (const { arrow, level, label } of legs) if (label && (level === ROOT || around.has(level))) { const l = old.labels.get(arrow.id), { du, dv } = size(label); units.push({ label: arrow.id, u: l.side < 0 ? l.u - du - BY : l.u - BY, v: l.v, du: du + 2 * BY, dv }); }
  for (const x of units) x.on = x.v >= box.v + box.dv - 1 ? grown.v : 0;
  const pushes = (a, b) => b.u >= a.u + a.du - 1 && (a.u + grown.u >= b.u + b.du || (a.v < b.v + b.dv && b.v < a.v + a.dv)), wide = [id, ...around].map(f => old.places.get(f));
  const aside = new Set(units.filter(x => wide.some(w => pushes(w, x) && w.v < x.v + x.dv && x.v < w.v + w.dv)));
  for (const a of aside) for (const b of units) if (pushes(a, b)) aside.add(b); // the set grows while we go through it
  const moved = new Map(units.map(x => [x.id ?? `label ${x.label}`, { u: aside.has(x) ? grown.u : 0, v: x.on }])), none = { u: 0, v: 0 };

  const result = { places: new Map(), labels: new Map(), ports: new Map() };
  (function walk(items, by) {
    for (const i of items) {
      const p = old.places.get(i.id), here = by ?? moved.get(i.id) ?? none, more = around.has(i.id) ? grown : none;
      moved.set(i.id, here);
      result.places.set(i.id, { u: p.u + here.u, v: p.v + here.v, du: p.du + more.u, dv: p.dv + more.v });
      if (i.items && i.id !== id) walk(i.items, around.has(i.id) ? undefined : here);
    }
  })(graph.items);
  for (const { arrow: { id: a }, level, from, to, label } of legs) {
    for (const [item, side, mate] of [[from ?? level, from === null ? 'top' : 'bottom', to], [to ?? level, to === null ? 'bottom' : 'top', from]]) {
      const key = portOf(a, item, side), u = old.ports.get(key);
      if (u === undefined || (around.has(item) && item !== level)) continue; // the border of a frame belongs to the leg inside it
      const other = mate && old.places.get(mate), beside = other && u >= box.u + box.du - 1 && (side === 'top' ? other.v >= box.v + box.dv : other.v + other.dv <= box.v); // the line runs past the opened box
      result.ports.set(key, u + (!around.has(item) ? moved.get(item).u : beside ? grown.u : mate ? moved.get(mate).u : 0));
    }
    if (label && old.labels.has(a)) { const l = old.labels.get(a), by = moved.get(`label ${a}`) ?? moved.get(level); result.labels.set(a, { ...l, u: l.u + by.u, v: l.v + by.v }); }
  }
  const at = { u: box.u, v: box.v };
  result.places.set(id, { ...at, du: inner.u, dv: inner.v });
  for (const kind of ['places', 'labels']) for (const [k, p] of inner[kind]) result[kind].set(k, { ...p, u: p.u + at.u, v: p.v + at.v });
  for (const [k, p] of inner.ports) result.ports.set(k, p + at.u);
  const reach = units.map(x => x.u + x.du + (aside.has(x) ? grown.u : 0));
  return { ...result, u: Math.max(old.u, ...reach, ...[id, ...around].map(f => { const p = result.places.get(f); return p.u + p.du; })), v: old.v + grown.v };
}

/** Makes room for a line: everything in a frame that is below `v` moves down by `more`, and so does what is below the frame. */
export function stretch(graph, legs, plan, frame, v, more) {
  const result = { ...plan, v: plan.v + more, places: new Map(plan.places), labels: new Map(plan.labels) };
  const down = (items, by) => { for (const i of items) { const p = result.places.get(i.id); result.places.set(i.id, { ...p, v: p.v + by }); if (i.items) { down(i.items, by); labels(i.id, () => true); } } };
  const labels = (level, below) => { for (const { arrow, level: l, label } of legs) if (label && l === level) { const at = result.labels.get(arrow.id); if (below(at)) result.labels.set(arrow.id, { ...at, v: at.v + more }); } };
  (function walk(items, level) {
    const inside = level === frame ? undefined : items.find(i => i.id === frame || (i.items && (function has(items) { return items.some(j => j.id === frame || (j.items && has(j.items))); })(i.items)));
    const from = inside ? plan.places.get(inside.id).v + plan.places.get(inside.id).dv : v;
    down(items.filter(i => i !== inside && plan.places.get(i.id).v >= from - 1), more);
    labels(level, at => at.v >= from - 1);
    if (!inside) return;
    const p = result.places.get(inside.id);
    result.places.set(inside.id, { ...p, dv: p.dv + more });
    walk(inside.items, inside.id);
  })(graph.items, ROOT);
  return result;
}
