/* What dagre does: which row each box gets, and through which rows and frames an arrow passes.
   dagre can't end an arrow at a frame, so such an arrow ends at a point inside it, before or after all its boxes. */
import { Graph, layout } from '@dagrejs/dagre';

/** Who is in what, and which arrows have to run backwards so that all others can run forwards. ranks: rows that are already fixed.
    early: arrows that come before all others, because those would put one end in the middle of the other, neither above nor below it. */
export function readGraph(graph, wanted, early = []) {
  const { items: top, arrows } = graph, { ranks, whole, below = [], turned = [] } = wanted;
  const items = new Map(), above = new Map();
  (function walk(list, parents) { for (const i of list) { items.set(i.id, i); above.set(i.id, parents); if (i.items) walk(i.items, [...parents, i.id]); } })(top, []);
  const isFrame = id => !!items.get(id).items?.length, leaves = id => (isFrame(id) ? items.get(id).items.flatMap(i => leaves(i.id)) : [id]);
  const next = new Map(), follow = (from, to) => { for (const a of from) next.set(a, new Set([...next.get(a) ?? [], ...to])); };
  const reaches = (from, goals) => { const seen = new Set(from); for (const a of seen) { if (goals.includes(a)) return true; for (const b of next.get(a) ?? []) seen.add(b); } return false; };
  const first = id => ranks.get(`top ${id}`) ?? ranks.get(id), last = id => ranks.get(`bottom ${id}`) ?? ranks.get(id);
  const ways = [], loops = [];
  for (const arrow of new Set([...early, ...arrows.filter(a => turned.includes(a.id)), ...arrows])) {
    const { from, to } = arrow;
    if (from === to) { loops.push(arrow); continue; }
    const inner = above.get(to).includes(from) ? 'from' : above.get(from).includes(to) && 'to'; // which end holds the other
    if (inner) { ways.push({ arrow, from, to, inner }); continue; }
    const a = leaves(from), b = leaves(to);
    const back = ranks ? last(from) >= first(to) : turned.includes(arrow.id) || reaches(b, a);
    if (back && !ranks && reaches(a, b)) return readGraph(graph, wanted, [arrow, ...early]);
    ways.push(back ? { arrow, from: to, to: from, back } : { arrow, from, to }); follow(back ? b : a, back ? a : b);
  }
  // More that should be below each other, where the arrows allow it: [boxes that are last in something, boxes that are first in the next].
  const orders = [];
  if (!ranks) for (const [a, b] of below) if (!reaches([b], [a])) { orders.push([[a], [b]]); follow([a], [b]); }
  // A frame goes before or after what its boxes point at as a whole, where the arrows allow it. That keeps things from standing beside half a frame.
  if (whole) for (const { from, to, inner } of ways) {
    if (inner) continue;
    const [a, b] = [[from, to], [to, from]].map(([me, other]) => leaves([...above.get(me), me].find(id => id !== other && !above.get(other).includes(id))));
    if (a.length + b.length === 2 || reaches(b, a)) continue;
    orders.push([a.filter(l => !a.some(n => next.get(l)?.has(n))), b.filter(l => !b.some(n => next.get(n)?.has(l)))]);
    follow(a, b);
  }
  return { items, above, isFrame, leaves, next, ways, loops, orders };
}

/**
 * Rows of cells in dagre's order: { kind: 'box' | 'line' | 'left' | 'right' | 'top' | 'bottom', id, frames, rank }.
 * 'left' and 'right' are the sides of a frame, one in each row. The id of a line is the one of its arrow.
 */
export function findRows({ items, above, isFrame, leaves, next, ways, orders }, ranks) {
  const g = new Graph({ multigraph: true, compound: true }).setGraph(ranks ? { ranker: fixed } : {}).setDefaultEdgeLabel(() => ({}));
  const frames = [...items.keys()].filter(isFrame), points = new Map(), HELP = 'help';
  function fixed(inner) {
    const borders = inner.nodes().filter(v => inner.node(v).dummy === 'border'); // the top and the bottom of each frame, in our order
    for (const v of inner.nodes()) inner.node(v).rank = ranks.get(v) ?? 0;
    inner.graph().nodeRankFactor = 1; // keeps dagre from taking out empty rows
    borders.forEach((v, i) => { inner.node(v).rank = ranks.get(`${i % 2 ? 'bottom' : 'top'} ${frames[i >> 1]}`); });
  }
  for (const id of items.keys()) g.setNode(id, { width: 100, height: 50 });
  for (const [id, parents] of above) if (parents.length) g.setParent(id, parents.at(-1));
  const point = (way, frame, first) => {
    const id = `${way.arrow.id} at ${frame}`, inside = leaves(frame), entered = new Set(inside.flatMap(l => [...next.get(l) ?? []]));
    points.set(id, { way, frame, first }); g.setNode(id, { width: 1, height: 1 }); g.setParent(id, frame);
    for (const l of inside) {
      if (first && !entered.has(l)) g.setEdge(id, l, { weight: 0 }, HELP);
      if (!first && !inside.some(n => next.get(l)?.has(n))) g.setEdge(l, id, { weight: 0 }, HELP);
    }
    return id;
  };
  for (const w of ways) {
    const from = isFrame(w.from) ? point(w, w.from, w.inner === 'from') : w.from, to = isFrame(w.to) ? point(w, w.to, w.inner !== 'to') : w.to;
    g.setEdge(from, to, { weight: 2 }, w.arrow.id);
  }
  // What points at a frame comes before everything in it, also before the points of other arrows, and what it points at after.
  for (const { way, frame, first } of points.values()) if (!way.inner) for (const [id, p] of points) {
    if (p.way === way || p.first !== first || ![p.frame, ...above.get(p.frame)].includes(frame)) continue;
    for (const l of leaves(first ? way.from : way.to)) first ? g.setEdge(l, id, { weight: 0 }, HELP) : g.setEdge(id, l, { weight: 0 }, HELP);
  }
  for (const [a, b] of orders) for (const from of a) for (const to of b) g.setEdge(from, to, { weight: 0, minlen: 2 }, HELP);
  const rows = [], DONE = new Error('dagre has done its part');
  const customOrder = (inner, order) => { // the only place where the rows and the lines through them can be seen
    order(inner);
    const edges = new Map(frames.flatMap(f => [[inner.node(f).borderTop, 'top'], [inner.node(f).borderBottom, 'bottom']]));
    for (const v of inner.nodes()) {
      const { rank, order: at, borderType, edgeObj } = inner.node(v), line = edgeObj?.name ?? points.get(v)?.way.arrow.id, around = [];
      if (inner.children(v).length || line === HELP) continue;
      for (let f = inner.parent(v); f !== undefined; f = inner.parent(f)) around.unshift(f);
      const kind = borderType ? borderType.slice(6).toLowerCase() : edges.get(v) ?? (line ? 'line' : 'box');
      (rows[rank] ??= []).push({ kind, id: line ?? (kind === 'box' ? v : around.at(-1)), point: points.has(v) ? v : undefined, frames: around, rank, at });
    }
    throw DONE; // the rest is about coordinates, which we find ourselves, and it fails for some big diagrams (3.1.5)
  };
  try { layout(g, { customOrder }); } catch (error) { if (error !== DONE) throw error; }
  return [...rows].map(row => (row ?? []).sort((a, b) => a.at - b.at));
}
