/* The diagram as layers: which arrows run backwards, which rank everything is on, and a chain of points for every arrow.
   `across` is along a rank and `along` goes from rank to rank, so one way of thinking is enough for both directions. */
import { findRanks } from './dot.mjs';

const LABEL = 6, LOOP = 22; // from a line to its label, and how far an arrow to the same box goes out

/** `turned` has the arrows whose direction is known already: Map arrow id → whether it runs backwards. */
export function model(graph, down, narrow, turned = new Map()) {
  const nodes = new Map(), frames = new Map(), turn = s => (down ? { across: s.width, along: s.height } : { across: s.height, along: s.width });
  (function walk(items, frame) {
    for (const i of items) {
      const size = i.size(narrow);
      if (i.items) { frames.set(i.id, { parent: frame, boxes: [], least: size.width }); walk(i.items, i.id); }
      else {
        nodes.set(i.id, { ...turn(size), box: turn(size), frame, tips: i.node?.typeName === 'Choice' });
        for (let f = frame; f; f = frames.get(f).parent) frames.get(f).boxes.push(i.id);
      }
    }
  })(graph.items, null);
  const within = (id, frame) => { for (let f = (nodes.get(id) ?? { frame: frames.get(id)?.parent }).frame; f; f = frames.get(f).parent) if (f === frame) return true; return false; };

  // An arrow to itself is a loop beside the box, and the box gets wider by it.
  const loops = graph.arrows.filter(a => a.from === a.to && nodes.has(a.from)).map(a => {
    const n = nodes.get(a.from), label = a.label && turn(a.label), loop = { arrow: a, box: a.from, at: n.across + LOOP, label };
    n.across += LOOP + (label ? LABEL + label.across : 0) + 4;
    n.along = Math.max(n.along, label?.along ?? 0);
    return loop;
  });

  // Inside a frame everything is after its entrance and before its exit. An arrow that would close a circle is laid out the other way round.
  const next = new Map(), link = (a, b) => next.set(a, [...next.get(a) ?? [], b]), entrance = f => `in ${f}`, exit = f => `out ${f}`;
  for (const [id, { frame }] of [...nodes, ...[...frames].map(([id, f]) => [id, { frame: f.parent }])]) if (frame) {
    link(entrance(frame), frames.has(id) ? entrance(id) : id); link(frames.has(id) ? exit(id) : id, exit(frame));
  }
  const reaches = (from, to, seen = new Set()) => from === to || (!seen.has(from) && (seen.add(from), (next.get(from) ?? []).some(n => reaches(n, to, seen))));
  const tail = (id, other) => (!frames.has(id) ? id : within(other, id) ? entrance(id) : exit(id)), head = (id, other) => (!frames.has(id) ? id : within(other, id) ? exit(id) : entrance(id));
  const chains = graph.arrows.filter(a => a.from !== a.to || frames.has(a.from)).map(a => {
    const ways = [[tail(a.from, a.to), head(a.to, a.from), false], [tail(a.to, a.from), head(a.from, a.to), true], [entrance(a.from), exit(a.to), false]];
    const [from, to, back] = ways.find(([u, v, back]) => (turned.has(a.id) ? back === turned.get(a.id) : !reaches(v, u))) ?? ways[0];
    link(from, to);
    // Every arrow to or from a frame has its own point on the border.
    const end = (id, frame) => { if (nodes.has(id)) return id; const own = `${id} ${a.id}`; nodes.set(own, { across: 0, along: 0, frame, border: id.startsWith('in ') ? 'start' : 'end' }); return own; };
    return { arrow: a, back, from: end(from, back ? a.to : a.from), to: end(to, back ? a.from : a.to), label: a.label && turn(a.label) };
  });
  return { nodes, frames, chains, loops, within, down };
}

/** Lets dot decide the rank of every box: Map id → 0, 1, 2 ... */
export function ranks({ nodes, frames, chains }, { newrank, apart = [] }) {
  const edges = chains.map(c => ({ from: c.from, to: c.to, minlen: c.label ? 2 : 1 }));
  for (const [id, { border, frame }] of nodes) if (border) for (const b of frames.get(frame).boxes) edges.push(border === 'start' ? { from: id, to: b, weight: 0 } : { from: b, to: id, weight: 0 });
  for (const [from, to] of apart) edges.push({ from, to, weight: 0 });
  return findRanks({ nodes, frames, edges, newrank });
}

/** Puts boxes of ranks wider than `limit` on several ranks, in the order of the author. Null if there are none. */
export function wrap({ nodes }, rank, limit) {
  const rows = [];
  for (const [id, r] of rank) (rows[r] ??= []).push(id);
  const result = new Map();
  let next = 0, changed = false;
  for (const row of rows) {
    let width = 0, first = true;
    for (const id of row ?? []) if (!nodes.get(id).border) { // in the order of the author
      const wide = nodes.get(id).across + 28;
      if (!first && width + wide > limit) { next++; width = 0; changed = true; }
      result.set(id, next); width += wide; first = false;
    }
    for (const id of row ?? []) if (nodes.get(id).border) result.set(id, next);
    next++;
  }
  return changed ? result : null;
}

/**
 * Gives every arrow one stop on each rank between its ends, with the label on one of them. Null if the ranks leave no room for that.
 * labels has the ranks of labels that are known already: Map arrow id → rank. beside has the thing a stop goes on from
 * straight: Map id of the stop → id. Arrows into the frame `into` are inside it as early as possible.
 */
export function stops(m, rank, { labels = new Map(), beside = new Map(), into } = {}) {
  const nodes = new Map(m.nodes), width = [], chains = [], spans = new Map();
  const wide = (r, by) => { width[r] = (width[r] ?? 0) + by; };
  for (const [id, n] of nodes) wide(rank.get(id), n.across + 28);
  for (const [id, n] of nodes) for (let f = n.frame; f; f = m.frames.get(f).parent) { const [first, last] = spans.get(f) ?? [Infinity, -1], r = rank.get(id); spans.set(f, [Math.min(first, r), Math.max(last, r)]); }
  const isIn = (frame, f) => { for (; frame; frame = m.frames.get(frame).parent) if (frame === f) return true; return false; };
  // A stop is in the frame its arrow comes from or goes to, as long as that frame reaches so far.
  const frameAt = (r, c, id) => {
    for (const end of beside.has(id) ? [beside.get(id)] : isIn(nodes.get(c.to).frame, into) ? [c.to, c.from] : [c.from, c.to]) for (let f = nodes.get(end).frame; f; f = m.frames.get(f).parent) { const [first, last] = spans.get(f); if (r >= first && r <= last) return f; }
    return null;
  };
  for (const given of m.chains) {
    const c = { ...given, ids: [] };
    let first = rank.get(c.from), last = rank.get(c.to);
    if (last < first) { [c.from, c.to, c.back] = [c.to, c.from, !c.back]; [first, last] = [last, first]; if (nodes.get(c.from).border || nodes.get(c.to).border) return null; }
    if (last - first < (c.label ? 2 : 1)) return null;
    const between = Array.from({ length: last - first - 1 }, (_, i) => first + 1 + i);
    for (const r of between) wide(r, 18);
    const middle = (first + last) / 2, at = c.label && (labels.get(c.arrow.id) ?? between.reduce((a, b) => (width[b] < width[a] - 1 || (Math.abs(width[b] - width[a]) <= 1 && Math.abs(b - middle) < Math.abs(a - middle)) ? b : a)));
    if (c.label) wide(at, c.label.across);
    for (const r of between) {
      const id = `${c.arrow.id} ${r}`, label = r === at && c.label;
      nodes.set(id, { across: label ? label.across + LABEL : 0, along: label ? label.along : 0, frame: frameAt(r, c, id), stop: true, label });
      rank.set(id, r); c.ids.push(id);
    }
    chains.push(c);
  }
  // A frame is on all ranks between its first and its last one, so that nothing else gets in there.
  for (const [f, [first, last]] of spans) for (let r = first; r <= last; r++) if (![...nodes].some(([id, n]) => rank.get(id) === r && isIn(n.frame, f))) { nodes.set(`${f} ${r}`, { across: 0, along: 0, frame: f, stop: true }); rank.set(`${f} ${r}`, r); }
  // Ranks with nothing but passing arrows are not needed.
  const used = [...new Set([...rank].filter(([id]) => !nodes.get(id).stop || nodes.get(id).label).map(([, r]) => r))].sort((a, b) => a - b);
  for (const [id, r] of rank) if (!used.includes(r)) { nodes.delete(id); rank.delete(id); }
  for (const c of chains) c.ids = [c.from, ...c.ids.filter(id => nodes.has(id)), c.to];
  for (const [id, r] of rank) rank.set(id, used.indexOf(r));
  return { ...m, nodes, chains, rank, count: used.length };
}

export { LABEL, LOOP };
