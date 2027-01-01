/* What Graphviz does for us. Dot works in phases and can stop after each of them, so it is used as three separate tools:
   ranks (phase 1), order on the ranks (phase 2), and places, which is phase 1 again with one rank for each pixel. */
import { instance } from '@viz-js/viz';

const viz = await instance(), q = text => JSON.stringify(String(text));
const attributes = o => `[${Object.entries(o).filter(([, v]) => v !== undefined).map(([k, v]) => `${k}=${v}`).join(',')}]`;

/** Runs dot up to a phase. Returns what it wrote on every node. */
function run(phase, body, options = '') {
  const { status, output, errors } = viz.render(`digraph{graph[phase=${phase}${options}];\n${body}}`, { format: 'dot_json' });
  if (status !== 'success') throw new Error(`Graphviz: ${errors.map(e => e.message).join('; ')}`);
  return new Map((JSON.parse(output).objects ?? []).filter(o => o.rank !== undefined).map(o => [o.name, { rank: +o.rank, order: +o.order }]));
}
/** Nodes in the clusters they belong to, in the order given. nodes: Map id → { frame }, frames: Map id → { parent } */
function clusters(nodes, frames) {
  const inside = new Map([[null, []]]), into = f => { if (!inside.has(f)) { inside.set(f, []); into(frames.get(f).parent).push(() => `subgraph ${q(`cluster_${f}`)}{${write(f)}}`); } return inside.get(f); };
  for (const [id, n] of nodes) into(n.frame).push(() => `${q(id)};`);
  const write = f => inside.get(f).map(text => text()).join('\n');
  return write(null);
}
const arrows = edges => edges.map(({ from, to, ...a }) => `${q(from)}->${q(to)}${attributes(a)};`).join('\n');

/** Map id → rank, so that arrows go down and are short. newrank: without it, every frame is ranked on its own first. */
export function findRanks({ nodes, frames, edges, newrank }) {
  const found = run(1, `${clusters(nodes, frames)}\n${arrows(edges)}`, newrank ? ',newrank=true' : '');
  return new Map([...nodes.keys()].map(id => [id, found.get(id).rank]));
}

/** The order on every rank with few crossings. Takes and returns rows of ids; the order given is where dot starts. */
export function findOrder({ nodes, frames, edges, rows }) {
  const inOrder = new Map(rows.flat().map(id => [id, nodes.get(id)]));
  const same = rows.map(r => `{rank=same;${r.map(q).join(';')}}`), down = rows.slice(1).map((r, i) => ({ from: rows[i][0], to: r[0], weight: 0, style: 'invis' }));
  const found = run(2, `${clusters(inOrder, frames)}\n${arrows([...edges, ...down])}\n${same.join('\n')}`, ',newrank=true');
  return rows.map(r => [...r].sort((a, b) => found.get(a).order - found.get(b).order));
}

/**
 * Places on one axis, in whole pixels: Map name → place.
 * apart  [from, to, distance]: `to` is at least that far after `from`
 * near   [a, b, offset, weight]: `b` should be at `a` + offset. The sum of all distances from there, times their weight, is the least possible
 */
export function findPlaces(names, apart, near) {
  const edges = apart.map(([from, to, distance]) => ({ from, to, minlen: Math.ceil(distance), weight: 0 }));
  near.forEach(([a, b, offset, weight], i) => { const by = Math.round(offset); edges.push({ from: `~${i}`, to: a, minlen: Math.max(0, -by), weight }, { from: `~${i}`, to: b, minlen: Math.max(0, by), weight }); });
  for (const name of names) edges.push({ from: '~', to: name, minlen: 0, weight: 0 }); // one piece, or dot would move every piece to the start
  const found = run(1, arrows(edges));
  return new Map(names.map(n => [n, found.get(n).rank]));
}
