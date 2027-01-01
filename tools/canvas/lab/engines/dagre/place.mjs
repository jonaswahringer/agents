/* Turns a plan into a drawing. Everything here thinks from top to bottom: x is the axis along the rows, y the one along
   the arrows. For left to right, width and height change places at the start and at the end. */
import { settle } from './settle.mjs';

const LINE = 18;  // from a line to what is beside it
const TIP = 24;   // from a box to the first bend: a tip, a number and the curve
const BOX = 28;   // between two boxes in a row
const FREE = Infinity;

/** hold: id → [x, y], where things should stay, counted from the top left corner of `around`. */
export function place(plan, direction, narrow, hold) {
  const { items, rows, ways, boxes, tops, bottoms, frames, loops } = plan, down = direction === 'DOWN';
  const turn = ({ width, height }) => (down ? { width, height } : { width: height, height: width });
  const pad = down ? { left: 16, right: 16, top: 40, bottom: 16 } : { left: 40, right: 16, top: 16, bottom: 16 };
  const labels = new Map([...ways.map(w => w.arrow), ...loops].filter(a => a.label).map(a => [a.id, turn(a.label)]));
  const sizes = new Map(), loopsAt = new Map(loops.map(l => [l.from, loops.filter(o => o.from === l.from)]));
  for (const id of boxes.keys()) sizes.set(id, turn({ height: 60, ...items.get(id).size(narrow) }));
  // An arrow from something to itself stands right of it. Several are like stairs: the next one starts higher up and runs further out, past the label before it.
  const loopRoom = id => (loopsAt.get(id) ?? []).reduce((sum, l) => sum + 26 + (labels.get(l.id)?.width ?? 0), 0);
  const loopSpan = (l, k, all) => { // from the top of the box. At a frame only the first 100 pixels are used, which all frames have.
    const step = (sizes.get(l.from)?.height ?? 100) / all.length, start = (all.length - 1 - k) * step, size = labels.get(l.id)?.height ?? 0, text = start + Math.max(0, (step - size) / 2);
    return { from: start + step * 0.3, to: start + step * 0.7, text, end: Math.max(start + step * 0.7, text + size) };
  };
  const title = id => items.get(id).size(narrow).width;

  /* Along the rows. Everything in a row keeps its order, and a line has one x for all rows, unless the order forbids it. */
  const name = new Map();
  const variable = key => { if (!name.has(key)) name.set(key, name.size); return name.get(key); };
  const side = (id, which) => variable(`${which} ${id}`);
  for (const c of [...rows.flat(), ...ways.flatMap(w => w.cells)]) {
    c.v = variable(c.kind === 'line' ? c : c.kind === 'box' ? c.id : `${c.kind} ${c.id}`);
    [c.before, c.after] = [0, c.kind === 'box' ? sizes.get(c.id).width + loopRoom(c.id) : c.kind === 'right' ? loopRoom(c.id) : 0];
  }
  // A label is right of its line, or above it when the line runs to the right.
  for (const { label, arrow } of ways) if (label) [label.before, label.after] = down ? [0, labels.get(arrow.id).width + 6] : [labels.get(arrow.id).width + 4, 0];
  const gapX = (a, b) => (a.kind === 'left' ? (b.kind === 'right' ? 0 : pad.left) : b.kind === 'right' ? pad.right : a.kind === 'line' || b.kind === 'line' ? (a.kind === 'line' && a.after ? 10 : LINE) : BOX);
  const rulesX = rows.flatMap(row => row.slice(1).map((b, i) => [row[i].v, b.v, row[i].after + gapX(row[i], b) + b.before]));
  // Arrows that end at the top or bottom of a frame keep away from its corners, from each other, and from those that run through.
  for (const f of [...tops.values(), ...bottoms.values()]) {
    const here = ways.flatMap(w => w.cells.map((c, k) => ({ c, next: (f.kind === 'top' ? w.cells[k - 1] ?? w.start : w.cells[k + 1] ?? w.end).i }))).filter(({ c }) => c.rank === f.rank && (c.stub === f || c.frames?.at(-1) === f.id));
    const through = here.filter(h => !h.c.stub).sort((a, b) => a.c.i - b.c.i);
    for (const h of here) h.slot = h.c.stub ? through.filter(t => t.next < h.next).length - 0.5 : through.indexOf(h);
    const list = [side(f.id, 'left'), ...here.sort((a, b) => a.slot - b.slot || a.next - b.next).map(h => h.c.v), side(f.id, 'right')];
    list.slice(1).forEach((v, i) => rulesX.push([list[i], v, i && i < list.length - 2 ? LINE : 14]));
  }
  join(ways, rulesX);
  for (const f of frames) rulesX.push([side(f, 'left'), side(f, 'right'), down ? title(f) : 50]);
  const [left, right] = [variable('page left'), variable('page right')];
  for (const row of rows) if (row.length) rulesX.push([left, row[0].v, row[0].before], [row.at(-1).v, right, row.at(-1).after]);

  const inside = (id, frame, page) => (plan.above.get(id).length ? frame(plan.above.get(id).at(-1)) : page);
  const close = (a, b, pull) => ({ a, b, lo: 0, hi: 0, mid: 0, bend: 0, pull, centre: 0 });
  const wishesX = [close(right, left, 0.5), ...frames.map(f => close(side(f, 'right'), side(f, 'left'), 0.1))];
  // Arrows at one side of a box share it: each gets the part that leaves room for the others.
  const ports = new Map();
  for (const w of ways) for (const [box, c, which] of [[w.start, w.cells[0], 'out'], [w.end, w.cells.at(-1), 'in']]) if (box.kind === 'box') ports.set(`${which} ${box.id}`, [...ports.get(`${which} ${box.id}`) ?? [], { w, c, which, box }]);
  for (const list of ports.values()) {
    const { id, v } = list[0].box, { width } = sizes.get(id), n = list.length - 1;
    const corner = down && items.get(id).node?.typeName === 'Choice' ? 22 : Math.min(14, width / 4), step = n ? Math.min(LINE, (width - 2 * corner) / n) : 0;
    list.sort((a, b) => a.c.i - b.c.i).forEach(({ w, c, which }, k) => {
      w[which] = { lo: corner + k * step, hi: width - corner - (n - k) * step };
      wishesX.push({ a: c.v, b: v, ...w[which], mid: width * (k + 1) / (n + 2), bend: 30, pull: 0.1, centre: 0.002 });
    });
  }
  for (const w of ways) w.cells.slice(1).forEach((c, i) => { if (c.v !== w.cells[i].v) wishesX.push({ ...close(c.v, w.cells[i].v, 0.1), bend: 30 }); });
  for (const [id, { v }] of boxes) wishesX.push(close(v, inside(id, f => side(f, 'left'), left), 0.005));
  const stayX = stay(hold, 0, id => (boxes.has(id) ? variable(id) : side(id, 'left')));
  const x = settle(name.size, rulesX, [...wishesX, ...stayX.wishes], stayX.start), at = c => x[c.v];

  const turns = rows.map(() => []);
  for (const w of ways) {
    const port = (p, box, c) => (p ? Math.min(at(box) + p.hi, Math.max(at(box) + p.lo, at(c))) : at(c));
    w.turns = []; w.startX = w.endX = port(w.out, w.start, w.cells[0]);
    let { rank } = w.start;
    const go = (to, next) => { if (Math.abs(to - w.endX) > 0.5) { const t = { kind: 'turn', w, from: w.endX, to, rank }; turns[rank].push(t); w.turns.push(t); w.endX = to; } rank = next; };
    for (const c of w.cells) { go(at(c), c.rank); if (c === w.label) w.beforeLabel = w.turns.at(-1); }
    go(port(w.in, w.end, w.cells.at(-1)), w.end.rank);
  }
  turns.forEach((list, rank) => { turns[rank] = stack(list); });

  /* Along the arrows. What is above something else in the rows stays above it, if the two would ever meet. */
  const things = []; let count = 0;
  const thing = (t, lo, hi, height) => things.push(Object.assign(t, { lo, hi, height, h: count++ }));
  plan.all.forEach((row, rank) => {
    for (const c of row) {
      if (c.kind === 'box') thing(c, at(c), at(c) + sizes.get(c.id).width, sizes.get(c.id).height);
      if (c.kind === 'top' || c.kind === 'bottom') thing(c, x[side(c.id, 'left')], x[side(c.id, 'right')], 0);
      if (loopsAt.has(c.id) && (c.kind === 'box' || c.kind === 'top')) things.push({ kind: 'loops', rank, lo: c.hi + 9, hi: c.hi + loopRoom(c.id), height: Math.max(...loopsAt.get(c.id).map(loopSpan).map(l => l.end)), h: c.h });
    }
    for (const w of ways) if (w.label?.rank === rank) { const line = w.beforeLabel?.to ?? w.startX; thing(w.text = { kind: 'label', w, rank }, line - w.label.before, line + w.label.after, labels.get(w.arrow.id).height); }
    for (const t of turns[rank]) thing(t, Math.min(t.from, t.to), Math.max(t.from, t.to), 0);
  });
  const gapY = (a, b) => {
    const own = [a.w?.end, a.w?.start].includes(b) || [b.w?.end, b.w?.start].includes(a), has = kind => a.kind === kind || b.kind === kind;
    if (a.kind === 'top' && b.kind !== 'bottom') return pad.top;
    if (b.kind === 'bottom') return own ? TIP : pad.bottom;
    if (a.kind === 'turn' && b.kind === 'turn') return 14;
    if (has('turn')) return has('label') ? 8 : own ? TIP : 14;
    return has('label') ? (own ? LINE : 8) : 32;
  };
  const [top, bottom] = [count++, count++], rulesY = things.flatMap(t => [[top, t.h, 0], [t.h, bottom, t.height]]);
  things.forEach((b, j) => things.slice(0, j).forEach(a => {
    if (a.lo < b.hi + 8 && b.lo < a.hi + 8 && (a.rank < b.rank || a.kind === 'turn' || b.kind === 'turn')) rulesY.push([a.h, b.h, a.height + gapY(a, b)]);
  }));
  for (const w of ways) rulesY.push([w.start.h, w.end.h, w.start.height + 32]);
  if (!down) for (const f of frames) rulesY.push([tops.get(f).h, bottoms.get(f).h, title(f)]);
  const wishesY = [close(bottom, top, 0.3), ...frames.map(f => close(bottoms.get(f).h, tops.get(f).h, 0.3))];
  for (const w of ways) {
    const path = [w.start, ...[...w.turns, ...(w.label ? [w.text] : [])].sort((a, b) => a.h - b.h), w.end];
    path.slice(1).forEach((b, i) => { const { h, height } = path[i]; wishesY.push({ a: b.h, b: h, lo: height, hi: height, mid: height, bend: 0, pull: 0.1, centre: 0.001 }); });
  }
  for (const row of rows) row.filter(c => c.kind === 'box').forEach((c, i, all) => { if (i) wishesY.push({ ...close(c.h, all[i - 1].h, 0.01), bend: 20 }); });
  for (const [id, { h }] of boxes) wishesY.push(close(h, inside(id, f => tops.get(f).h, top), 0.005));
  const stayY = stay(hold, 1, id => (boxes.get(id) ?? tops.get(id)).h);
  const y = settle(count, rulesY, [...wishesY, ...stayY.wishes], stayY.start);

  /* Out, with width and height where they belong. One pixel around for the borders. */
  const point = (px, py) => (down ? { x: px - x[left] + 1, y: py - y[top] + 1 } : { x: py - y[top] + 1, y: px - x[left] + 1 });
  const places = new Map(), routes = new Map();
  const rect = id => {
    if (boxes.has(id)) return { px: at(boxes.get(id)), py: y[boxes.get(id).h], ...sizes.get(id) };
    const px = x[side(id, 'left')], py = y[tops.get(id).h];
    return { px, py, width: x[side(id, 'right')] - px, height: y[bottoms.get(id).h] - py };
  };
  for (const id of items.keys()) { const r = rect(id); places.set(id, { ...point(r.px, r.py), ...turn(r) }); }
  for (const w of ways) {
    const points = [[w.startX, y[w.start.h] + w.start.height], ...w.turns.flatMap(t => [[t.from, y[t.h]], [t.to, y[t.h]]]), [w.endX, y[w.end.h]]].map(p => point(...p));
    routes.set(w.arrow.id, { points: w.back ? points.reverse() : points, label: w.label ? point(w.text.lo + (down ? 6 : 0), y[w.text.h]) : null });
  }
  for (const [id, list] of loopsAt) {
    const { px, py, width } = rect(id); let out = px + width;
    for (const [k, l] of list.entries()) {
      const { from, to, text } = loopSpan(l, k, list), label = labels.get(l.id); out += 22;
      routes.set(l.id, { points: [[px + width, from], [out, from], [out, to], [px + width, to]].map(([a, b]) => point(a, py + b)), label: label ? point(out + 4, py + text) : null });
      out += 4 + (label?.width ?? 0);
    }
  }
  // The rows can leave no other way than through a frame. Then another plan is needed.
  const through = ways.some(w => w.turns.some(t => [...tops.values()].some(f => ![w.from, w.to].some(id => id === f.id || plan.above.get(id).includes(f.id)) && t.lo < f.hi && t.hi > f.lo && y[t.h] > y[f.h] && y[t.h] < y[bottoms.get(f.id).h])));
  const total = turn({ width: x[right] - x[left] + 2, height: y[bottom] - y[top] + 2 });
  return { width: Math.ceil(total.width), height: Math.ceil(total.height), places, routes, through };
}

/** Gives all cells of an arrow the same variable, as long as no rule says that one has to be before the other. */
function join(ways, rules) {
  const root = new Map(), find = v => { while (root.has(v)) v = root.get(v); return v; }, next = new Map();
  for (const [a, b] of rules) next.set(a, [...next.get(a) ?? [], b]);
  const before = (from, to) => { const seen = new Set([from]); for (const v of seen) { if (v === to) return true; for (const b of next.get(v) ?? []) seen.add(find(b)); } return false; };
  for (const { cells } of ways) cells.slice(1).forEach((c, i) => {
    const a = find(cells[i].v), b = find(c.v);
    if (a !== b && !before(a, b) && !before(b, a)) { root.set(b, a); next.set(a, [...next.get(a) ?? [], ...next.get(b) ?? []]); }
  });
  for (const r of rules) { r[0] = find(r[0]); r[1] = find(r[1]); }
  for (const { cells } of ways) for (const c of cells) c.v = find(c.v);
}

/** Where turns between the same two rows go above each other, so that they cross as little as possible. */
function stack(list) {
  const order = [], within = (x, t) => x > Math.min(t.from, t.to) && x < Math.max(t.from, t.to);
  const cost = (a, b) => within(a.to, b) + within(b.from, a) + (Math.abs(a.to - b.from) < 8 ? 50 : 0); // with a above b. 50: they would share a line
  for (const t of list) {
    const costs = Array.from({ length: order.length + 1 }, (_, i) => order.reduce((sum, o, j) => sum + (j < i ? cost(o, t) : cost(t, o)), 0));
    order.splice(costs.indexOf(Math.min(...costs)), 0, t);
  }
  // Two that change places share a line in any order, so one of them stops a little beside it.
  order.forEach((a, i) => order.slice(i + 1).forEach(b => {
    const off = a.to - b.from, beside = (line, side, turn) => line + 7 * (Math.sign(side) || Math.sign(turn));
    if (Math.abs(off) >= 7) return;
    const next = a.w.turns[a.w.turns.indexOf(a) + 1];
    if (!next || b !== b.w.turns[0]) { a.to = beside(b.from, off, a.from - a.to); if (next) next.from = a.to; else a.w.endX = a.to; }
    else b.w.startX = b.from = beside(a.to, -off, b.to - b.from);
  }));
  return order;
}

/** Wishes to stay where it was, seen from the box that opened. What was beside or below it may be pushed away, but not further than needed. */
function stay(hold, axis, variable) {
  if (!hold) return { wishes: [], start: [] };
  const origin = hold.places.get(hold.around), list = [...hold.places];
  return { start: list.map(([id, p]) => [variable(id), p[axis]]), wishes: list.filter(([id]) => id !== hold.around).flatMap(([id, p]) => {
    const d = p[axis] - origin[axis], wish = { a: variable(id), b: variable(hold.around), lo: d, mid: d, bend: 0, centre: 0 };
    return [{ ...wish, hi: p.end[axis] > origin[axis] + 1 ? FREE : d, pull: 3 }, { ...wish, hi: d, pull: 0.3 }];
  }) };
}
