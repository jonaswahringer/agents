/* Everything about a diagram that does not depend on sizes: rows, the order in them, and the way of each arrow.
   One plan serves all widths. */
import { order } from './order.mjs';
import { findRows, readGraph } from './rows.mjs';

/** wanted: { whole, below } how to find the rows, or { ranks, order } from a plan whose rows and order should stay. */
export function makePlan(graph, wanted = {}) {
  const known = readGraph(graph, wanted), all = findRows(known, wanted.ranks), { above, isFrame } = known;
  const boxes = new Map(), tops = new Map(), bottoms = new Map(), ways = new Map(known.ways.map(w => [w.arrow.id, { ...w, cells: [] }])), by = { box: boxes, top: tops, bottom: bottoms };
  for (const c of all.flat()) { if (c.kind === 'line') ways.get(c.id).cells.push(c); else by[c.kind]?.set(c.id, c); }
  for (const w of ways.values()) {
    for (const c of w.cells) c.between = [w.from, w.to].sort().join(' ');
    w.start = boxes.get(w.from) ?? (w.inner === 'from' ? tops : bottoms).get(w.from);
    w.end = boxes.get(w.to) ?? (w.inner === 'to' ? bottoms : tops).get(w.to);
    // One that stays inside a frame and ends at its edge needs a place in every row up to there.
    const more = (c, from, to) => { const list = []; for (let rank = from; rank < to; rank++) { list.push({ ...c, rank, point: undefined }); all[rank].push(list.at(-1)); } return list; };
    if (w.inner) w.cells = w.inner === 'to' ? [...w.cells, ...more(w.cells.at(-1), w.cells.at(-1).rank + 1, w.end.rank)] : [...more(w.cells[0], w.start.rank + 1, w.cells[0].rank), ...w.cells];
    // An arrow to a frame stops at its edge, where it may end anywhere: that is what its stub is for.
    const stub = f => ({ kind: 'line', id: w.arrow.id, stub: f, rank: f.rank });
    const first = w.start.kind !== 'box' && w.inner !== 'from', last = w.end.kind !== 'box' && w.inner !== 'to';
    w.cells = [...(first ? [stub(w.start)] : []), ...w.cells.filter(c => (!first || c.rank > w.start.rank) && (!last || c.rank < w.end.rank)), ...(last ? [stub(w.end)] : [])];
    const borders = [...above.get(w.from), ...above.get(w.to)].flatMap(f => [tops.get(f).rank, bottoms.get(f).rank]), inRow = w.cells.filter(c => !c.stub && !borders.includes(c.rank)), half = (inRow[0].rank + inRow.at(-1).rank) / 2;
    if (w.arrow.label) w.label = inRow.reduce((a, b) => (Math.abs(b.rank - half) < Math.abs(a.rank - half) ? b : a));
  }
  const used = new Set([...ways.values()].flatMap(w => w.cells)), rows = all.map(row => row.filter(c => used.has(c) || ['box', 'left', 'right'].includes(c.kind)));
  const inRow = c => (c.stub ? rows[c.rank].find(o => o.kind === 'left' && o.id === c.stub.id) : c); // for the order, an arrow that ends at a frame ends at its side
  const links = [...ways.values()].flatMap(w => {
    const path = [w.start, ...w.cells, w.end].filter(c => c.kind === 'box' || c.kind === 'line').map(inRow);
    return path.slice(1).map((c, i) => [path[i], c]);
  });
  const { at, price, hit } = order(rows, links, new Map([...known.items.keys(), ...graph.arrows.map(a => a.id)].map((id, i) => [id, i])), wanted.order);
  return { ...known, ways: [...ways.values()], rows, all, boxes, tops, bottoms, frames: [...known.items.keys()].filter(isFrame), at, price, hit, wanted };
}
