/* Where things are on their rank. Dot finds the order, and then the places for that order; this says what has to be how far apart,
   and where on a box its arrows start and end. */
import { spread } from './channels.mjs';
import { findOrder, findPlaces } from './dot.mjs';

const GAP = 18, ROOM = { box: 13, line: 8, text: 2, frame: 8 }; // between lines on a box; around everything
const START = { down: { box: 16, line: 10, text: 12, frame: 16 }, right: { box: 40, line: 28, text: 40, frame: 40 } }, END = { box: 16, line: 10, text: 12, frame: 16 }; // inside a frame

/** The frames something is in, from the inside out. */
const framesOf = ({ frames }, frame) => { const list = []; for (let f = frame; f; f = frames.get(f).parent) list.push(f); return list; };
/** What is at the start and at the end of something: a box, or the line of an arrow with its text after it, or before it if the line is below. */
const ends = (n, down) => (n.box ? ['box', 'box'] : !n.label ? ['line', 'line'] : down ? ['line', 'text'] : ['text', 'line']);

/** The ids on every rank in a good order. Dot finds a better one when it starts from its own last one, and from the mirrored one: four in ten fewer crossings. */
export function order(s) {
  const { nodes, frames, chains } = s, edges = chains.flatMap(({ ids }) => ids.slice(1).map((to, i) => ({ from: ids[i], to }))), written = rowsOf(s);
  let best, fewest = Infinity, from = [written, written.map(row => [...row].reverse())];
  for (let round = 0; round < 3 && fewest; round++) from = from.map(rows => {
    const found = findOrder({ nodes, frames, edges, rows }), better = authored(s, found.map(row => [...row])), n = crossings(s, better);
    if (n < fewest) { fewest = n; best = better; }
    return found;
  });
  return best;
}
export function rowsOf({ nodes, rank, count }) {
  const rows = Array.from({ length: count }, () => []);
  for (const id of nodes.keys()) rows[rank.get(id)].push(id);
  return rows;
}

/** How many lines cross between ranks in this order. */
export function crossings({ chains }, rows) {
  const at = new Map(rows.flatMap(row => row.map((id, i) => [id, i]))), gaps = new Map();
  for (const { ids } of chains) ids.slice(1).forEach((to, i) => { const key = rows.findIndex(r => r.includes(ids[i])); gaps.set(key, [...gaps.get(key) ?? [], [at.get(ids[i]), at.get(to)]]); });
  let n = 0;
  for (const lines of gaps.values()) lines.forEach(([a, b], i) => { for (const [c, d] of lines.slice(0, i)) if ((a - c) * (b - d) < 0) n++; });
  return n;
}

/** Swaps neighbours where that saves a crossing, and back into the order of the author where it costs none. What is in `kept` stays. */
export function authored({ nodes, chains }, rows, kept = new Map()) {
  const written = new Map([...nodes.keys()].map((id, i) => [id, i])), near = new Map(), at = new Map();
  for (const { ids } of chains) ids.forEach((id, i) => near.set(id, [[...near.get(id)?.[0] ?? [], ...i ? [ids[i - 1]] : []], [...near.get(id)?.[1] ?? [], ...i < ids.length - 1 ? [ids[i + 1]] : []]]));
  for (const row of rows) row.forEach((id, i) => at.set(id, i));
  const between = (u, v) => [0, 1].reduce((n, way) => n + (near.get(u)?.[way] ?? []).reduce((m, a) => m + (near.get(v)?.[way] ?? []).filter(b => at.get(a) > at.get(b)).length, 0), 0);
  for (let round = 0, moved = true; moved && round < 20; round++) {
    moved = false;
    for (const row of rows) for (let i = 1; i < row.length; i++) {
      const [u, v] = [row[i - 1], row[i]];
      if (nodes.get(u).frame !== nodes.get(v).frame || kept.has(u) || kept.has(v)) continue;
      const better = between(u, v) - between(v, u);
      if (better > 0 || (better === 0 && nodes.get(u).box && nodes.get(v).box && written.get(u) > written.get(v))) { row[i - 1] = v; row[i] = u; at.set(v, i - 1); at.set(u, i); moved = true; }
    }
  }
  return rows;
}

/**
 * Sets node.at (the start), node.line for stops, and start and end of frames, for this order.
 * offsets  Map `id top|bottom` → Map arrow id → pixels from the start of the box; without it arrows are in the middle
 * s.tight  how much a narrow diagram is worth, compared with straight lines
 * stay     Map id → where it should rather be
 */
export function place(s, rows, { offsets, stay = new Map() } = {}) {
  const { nodes, frames, chains, down } = s, inner = down ? START.down : START.right, names = ['< ', '> '], apart = [], near = [];
  const from = id => (frames.has(id) ? `< ${id}` : id), to = id => (frames.has(id) ? `> ${id}` : id), wide = id => (frames.has(id) ? 0 : nodes.get(id).across);
  const kinds = id => (frames.has(id) ? ['frame', 'frame'] : ends(nodes.get(id), down));
  for (const [id, { frame }] of [...nodes, ...[...frames].map(([id, f]) => [id, { frame: f.parent }])]) { // in its frame, or in the diagram
    names.push(...new Set([from(id), to(id)]));
    const spare = frames.get(frame)?.spare ?? 0;
    apart.push([`< ${frame ?? ''}`, from(id), spare + (frame ? inner[kinds(id)[0]] : 0)], [to(id), `> ${frame ?? ''}`, spare + wide(id) + (frame ? END[kinds(id)[1]] : 0)]);
  }
  for (const [id, f] of frames) { apart.push([from(id), to(id), down ? f.least : 0]); near.push([from(id), to(id), 0, 2]); }
  near.push(['< ', '> ', 0, s.tight]);
  for (const row of rows) row.slice(1).forEach((v, i) => { // neighbours, or the biggest frames around them that the other is not in
    const [u, w] = [[row[i], v], [v, row[i]]].map(([a, b]) => { const others = framesOf(s, nodes.get(b).frame); return framesOf(s, nodes.get(a).frame).filter(f => !others.includes(f)).at(-1) ?? a; });
    apart.push([to(u), from(w), wide(u) + ROOM[kinds(u)[1]] + 2 + ROOM[kinds(w)[0]]]);
  });
  const line = id => { const n = nodes.get(id); return n.label && !down ? n.across : 0; };
  const port = (id, end, arrow) => { const n = nodes.get(id); return n.box ? offsets?.get(`${id} ${end}`)?.get(arrow) ?? n.box.across / 2 : line(id); };
  // Where two places are equally good, the line is straight at its start, and at a box that has no other.
  const alone = (id, end) => (nodes.get(id).box && offsets?.get(`${id} ${end}`)?.size === 1 ? 4 : 0);
  for (const { ids, arrow } of chains) ids.slice(1).forEach((v, i) => {
    const u = ids[i], stops = [u, v].filter(id => !nodes.get(id).box).length;
    near.push([u, v, port(u, 'bottom', arrow.id) - port(v, 'top', arrow.id), [2, 4, 16][stops] + alone(u, 'bottom') + alone(v, 'top') + (i ? 0 : 1)]);
  });
  for (const [id, at] of stay) near.push(['~', from(id), at + 10000, frames.has(id) ? 16 : nodes.get(id).box ? 6 : 1]);
  const places = findPlaces(names, apart, near);
  for (const [id, n] of nodes) { n.at = places.get(id); n.line = n.at + line(id); }
  for (const [id, f] of frames) { f.start = places.get(from(id)); f.end = places.get(to(id)); }
  for (const { ids } of chains) ids.slice(1).forEach((id, i) => { const n = nodes.get(id), { line, box } = nodes.get(ids[i]); if (!n.box && !box && Math.abs(n.line - line) < 2) { n.at += line - n.line; n.line = line; } }); // from rounding
  return s;
}

/** Three times, because where arrows are best on a box depends on where everything else is. */
export function refine(s, rows, stay) {
  place(s, rows, { stay });
  for (const [id, f] of s.frames) { // a frame that is only as wide as its title has its content in the middle
    const within = [...s.nodes.values()].filter(n => framesOf(s, n.frame).includes(id) && !n.border);
    f.spare = s.down ? Math.max(0, Math.floor((f.least - 32 - Math.max(...within.map(n => n.at + n.across)) + Math.min(...within.map(n => n.at))) / 2)) : 0;
  }
  for (let i = 0; i < 2; i++) place(s, rows, { stay, offsets: offsetsOf(s) });
  return settle(s, rows);
}
/** A single arrow is in the middle of its box, several are where they would like to be now. */
function offsetsOf(s) {
  const offsets = new Map();
  for (const [key, list] of pieces(s).sides) {
    const n = s.nodes.get(list[0].id);
    if (n.box) offsets.set(key, new Map(list.map(({ p, here }) => [p.arrow, list.length === 1 ? n.box.across / 2 : p[here] - n.at])));
  }
  return offsets;
}

/** Cuts the arrows into pieces from rank to rank, each from `a` on the upper rank to `b` on the lower one. Lines on a box are as straight as they can be. */
export function pieces({ nodes, frames, chains, rank }) {
  const list = chains.flatMap(chain => chain.ids.slice(1).map((to, i) => ({ chain, arrow: chain.arrow.id, from: chain.ids[i], to, gap: rank.get(chain.ids[i]) })));
  // The border of a frame is like the side of a box, as long as no other line passes its rank.
  const busy = new Set([...nodes].filter(([, n]) => n.stop && n.frame).map(([id, n]) => `${n.frame} ${rank.get(id)}`));
  const sideOf = (id, end) => { const n = nodes.get(id); return n.box ? `${id} ${end}` : n.border && !busy.has(`${n.frame} ${rank.get(id)}`) ? `${n.frame} ${n.border}` : null; };
  const range = id => { const n = nodes.get(id), f = frames.get(n.frame), corner = n.tips ? 20 : 10; return n.box ? [n.at + corner, n.at + n.box.across - corner] : [f.start + 14, f.end - 14]; };
  const middle = id => { const n = nodes.get(id); return n.box ? n.at + n.box.across / 2 : n.line; };
  const sides = new Map(), add = (key, entry) => sides.set(key, [...sides.get(key) ?? [], entry]);
  for (const p of list) {
    const upper = sideOf(p.from, 'bottom'), lower = sideOf(p.to, 'top');
    p.a = upper ? undefined : nodes.get(p.from).line; p.b = lower ? undefined : nodes.get(p.to).line;
    if (upper && lower) { const [l, r] = range(p.from), [L, R] = range(p.to), lo = Math.max(l, L), hi = Math.min(r, R); p.a = p.b = lo <= hi ? (lo + hi) / 2 : undefined; }
    p.a ??= lower ? middle(p.to) : p.b; p.b ??= upper ? middle(p.from) : p.a;
    if (upper) add(upper, { p, here: 'a', there: 'b', id: p.from });
    if (lower) add(lower, { p, here: 'b', there: 'a', id: p.to });
  }
  for (let round = 0; round < 3; round++) for (const ends of sides.values()) {
    const [lo, hi] = range(ends[0].id);
    ends.sort((u, v) => u.p[u.there] - v.p[v.there]);
    spread(ends.map(e => e.p[e.there]), lo, hi, GAP).forEach((at, i) => { ends[i].p[ends[i].here] = at; });
  }
  for (const p of list) if (Math.abs(p.a - p.b) < 2) { if (sideOf(p.from, 'bottom')) p.a = p.b; else p.b = p.a; }
  return { list, sides };
}

/** Takes out small steps: moves the stops of a line a little where there is room, so that it runs straight. */
function settle(s, rows, small = 16, free = 12) {
  const { nodes, frames, rank, down } = s;
  const fits = (id, by) => {
    const row = rows[rank.get(id)], i = row.indexOf(id), me = nodes.get(id), start = me.at + by, end = start + me.across, f = frames.get(me.frame);
    const far = other => (other.frame === me.frame ? free : free + (down ? 16 : 40)), [before, after] = [row[i - 1], row[i + 1]].map(x => nodes.get(x));
    return (!before || start - before.at - before.across >= far(before)) && (!after || after.at - end >= far(after)) && (!f || (start >= f.start + (down ? 10 : 28) && end <= f.end - 10));
  };
  for (let round = 0, moved = true; moved && round < 8; round++) {
    moved = false;
    const of = new Map();
    for (const p of pieces(s).list) of.set(p.chain, [...of.get(p.chain) ?? [], p]);
    for (const line of of.values()) line.forEach((p, i) => {
      if (moved || Math.abs(p.a - p.b) < 0.5 || Math.abs(p.a - p.b) >= small) return;
      for (const [way, here, there] of [[-1, 'a', 'b'], [1, 'b', 'a']]) { // moves the part before the step, or the one after it
        const run = [], by = p[there] - p[here], end = q => (way < 0 ? q.from : q.to);
        let k = i;
        while (line[k] && nodes.get(end(line[k])).stop) { run.push(end(line[k])); k += way; if (!line[k] || Math.abs(line[k].a - line[k].b) > 0.5) break; }
        const last = line[k], reachesBox = last && Math.abs(last.a - last.b) <= 0.5 && !nodes.get(end(last)).stop;
        if (!run.length || reachesBox || !run.every(id => fits(id, by))) continue;
        for (const id of run) { const n = nodes.get(id); n.at += by; n.line += by; }
        moved = true;
        return;
      }
    });
  }
  return s;
}
