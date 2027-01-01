/* Turns canvas texts into what an engine gets, the same way kit/diagram.mjs does, but with readable names. */
import { readFileSync } from 'node:fs';
import { read } from '../src/read.mjs';
import * as shape from '../kit/shapes.mjs';
import { star, system } from './generate.mjs';

const file = path => readFileSync(new URL(path, import.meta.url), 'utf8');
const SIZE = { Box: shape.boxSize, Choice: shape.choiceSize, Frame: shape.frameSize };

function diagram(text, name) {
  const { root, problems } = read(text, () => ({ place: '', url: null }));
  if (problems.length) throw new Error(problems.map(p => `${p.line}: ${p.message}`).join('\n'));
  let found;
  (function walk(value) {
    if (found || value === null || typeof value !== 'object') return;
    if (value.typeName === 'Diagram' && value.statementId === name) { found = value; return; }
    Object.values(value).forEach(walk);
  })(root);
  if (!found) throw new Error(`No diagram called ${name}`);
  return found;
}

function entry(node) {
  return { id: node.statementId, node, size: narrow => SIZE[node.typeName](node.props, narrow), ...(node.typeName === 'Frame' ? { items: node.props.items.map(entry) } : {}) };
}
function arrowsOf(node, prefix = 'a') {
  return node.props.arrows.map(({ props: p }, i) => {
    const text = p.label || p.action;
    return { id: `${prefix}${i}`, from: p.from.statementId, to: p.to.statementId, text, action: p.action, label: text ? shape.arrowLabelSize(text, p.action) : null };
  });
}
/** { name, items, arrows, direction } for one diagram of a canvas text. */
export function graphOf(name, text, diagramName) {
  const d = diagram(text, diagramName);
  return { name, items: d.props.items.map(entry), arrows: arrowsOf(d), direction: d.props.more?.direction };
}

export const all = items => items.flatMap(i => [i, ...(i.items ? all(i.items) : [])]);
const swap = (items, id, other) => items.map(i => (i.id === id ? other : i.items ? { ...i, items: swap(i.items, id, other) } : i));

/** The same diagram with one frame closed to a box. Arrows to what was inside now end at the box. */
export function closed(graph, id) {
  const frame = all(graph.items).find(i => i.id === id), inside = new Set(all(frame.items).map(i => i.id)), end = e => (inside.has(e) ? id : e);
  const node = { typeName: 'Box', props: { title: frame.node.props.title, kind: 'module', note: `${frame.items.length} parts`, more: { inside: true } } };
  return {
    ...graph, name: `${graph.name} closed`, items: swap(graph.items, id, { id, node, size: narrow => shape.boxSize(node.props, narrow) }),
    arrows: graph.arrows.map(a => ({ ...a, from: end(a.from), to: end(a.to) })).filter(a => !(a.from === id && a.to === id)),
  };
}
/** The same diagram with one box opened: a frame that holds another diagram. */
function opened(graph, id, inner) {
  const box = all(graph.items).find(i => i.id === id), node = { typeName: 'Frame', props: { title: box.node.props.title, items: [] } };
  return { ...graph, name: `${graph.name} open`, items: swap(graph.items, id, { id, node, size: () => shape.frameSize(node.props), items: inner.items }), arrows: [...graph.arrows, ...inner.arrows.map(a => ({ ...a, id: `in-${a.id}` }))] };
}

const architecture = file('../examples/architecture.canvas'), design = file('texts/canvas-design.canvas'), status = file('texts/canvas-status.canvas'), nasty = file('texts/nasty.canvas');

export const real = [
  graphOf('architecture', architecture, 'map'), graphOf('architecture-parts', architecture, 'parts'),
  graphOf('arrows', file('../examples/arrows.canvas'), 'map'), graphOf('flow', file('../examples/flow.canvas'), 'flow'),
  graphOf('design', design, 'map'), graphOf('status', status, 'system'), graphOf('status-explore', status, 'explore'), graphOf('status-retry', status, 'retry'),
];
export const hard = ['nested', 'hub', 'cycles', 'parallel', 'ownframe', 'selfarrow', 'longlabels', 'loners', 'crossed', 'frames', 'longtitle'].map(name => graphOf(name, nasty, name));
export const made = [6, 12, 25].flatMap(n => [1, 2, 3].map(seed => graphOf(`made-${n}-${seed}`, system(n, seed), 'd')));
export const big = () => [50, 100].map(n => graphOf(`made-${n}-1`, system(n, 1), 'd'));
export const stars = () => [6, 12, 25, 50, 100].map(n => graphOf(`star-${n}`, star(n), 'd'));

const find = name => [...real, ...hard, ...made].find(g => g.name === name);
const fromOpen = (name, id) => ({ name: `${name}/${id}`, id, closed: closed(find(name), id), open: find(name) });
/** Pairs to test what moves when a box opens. `id` is the box. */
export const pairs = [
  fromOpen('design', 'model'), fromOpen('status', 'command'), fromOpen('architecture', 'mac'),
  { name: 'architecture/server', id: 'server', closed: find('architecture'), open: opened(find('architecture'), 'server', find('architecture-parts')) },
  { name: 'flow/review', id: 'review', closed: find('flow'), open: opened(find('flow'), 'review', find('parallel')) },
  fromOpen('nested', 'nB'), fromOpen('frames', 'fB'), fromOpen('ownframe', 'oF'), fromOpen('longtitle', 'tF'),
  ...['made-12-1', 'made-12-2', 'made-12-3', 'made-25-1', 'made-25-2', 'made-25-3'].flatMap(name => { const f = all(find(name).items).find(i => i.items); return f ? [fromOpen(name, f.id)] : []; }),
];
export const everything = [...real, ...hard, ...made];
