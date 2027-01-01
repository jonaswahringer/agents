/* ELK's layered algorithm: a few tries with different strategies, lines made straighter, and the best one taken. */
import { createRequire } from 'node:module';
import { backward, cost, straighten, TIERS } from '../common.mjs';
import { rooms, touching } from './elk/room.mjs';
import { all, slide } from './elk/slide.mjs';
export { SMALLEST_SCALE } from '../common.mjs';

/* The one line to swap the engine: elkjs takes the same diagrams and options, and gives the same answers. */
const engine = new (createRequire(import.meta.url)(process.env.ELKJS ? 'elkjs/lib/elk.bundled.js' : '@openedges/elk-layout'))();

const L = 'elk.layered.';
/* Frames do not take these over from the diagram they are in, so every frame gets them too. */
const SPACING = {
  'elk.spacing.nodeNode': '28', 'elk.spacing.edgeNode': '18', 'elk.spacing.edgeEdge': '18', 'elk.spacing.edgeLabel': '10', 'elk.spacing.componentComponent': '36',
  [L + 'spacing.nodeNodeBetweenLayers']: '36', [L + 'spacing.edgeNodeBetweenLayers']: '24', [L + 'spacing.edgeEdgeBetweenLayers']: '14',
};
const ALWAYS = {
  'elk.algorithm': 'layered', 'elk.hierarchyHandling': 'INCLUDE_CHILDREN', 'elk.edgeRouting': 'ORTHOGONAL', 'elk.padding': '[top=1,left=1,bottom=1,right=1]',
  'elk.json.shapeCoords': 'ROOT', 'elk.json.edgeCoords': 'ROOT',
  [L + 'considerModelOrder.strategy']: 'NODES_AND_EDGES', [L + 'nodePlacement.strategy']: 'NETWORK_SIMPLEX', [L + 'nodePlacement.favorStraightEdges']: 'true',
};
/* No strategy is the best one for every diagram, and one more try takes a millisecond. */
const STRATEGIES = [
  {},
  { [L + 'layering.strategy']: 'MIN_WIDTH' }, // fewer crossings when arrows skip rows
  { [L + 'nodePlacement.strategy']: 'LINEAR_SEGMENTS' }, // narrower, for phones
  { [L + 'edgeLabels.centerLabelPlacementStrategy']: 'HEAD_LAYER' }, // labels of long arrows where there is room
];
/* Boxes that have a position keep the order of these positions within a row. */
const KEEP_ORDER = { [L + 'crossingMinimization.semiInteractive']: 'true' };
/* Against `cost`, where 1 is a diagram about 1.7 times as tall as the page is wide. */
const CROSSING = 0.06, BEND = 0.01, UNREST = 0.01; // for one crossing, one bend, one pixel of `unrest`
const OTHER = 0.05; // for not taking the first strategy, which keeps to the order of the text best

/**
 * One answer of ELK. `old` is the same diagram before a box opened.
 * `gates` and `least` are for a diagram that is only one frame: where arrows come through its border, as { arrow, side, at }, and its least size.
 */
async function run(graph, direction, narrow, strategy, { old, gates, least } = {}) {
  const back = backward(graph.arrows), busy = new Set(graph.arrows.flatMap(a => [a.from, a.to]));
  const pair = (width, height) => (direction === 'DOWN' ? `(${height},${width})` : `(${width},${height})`); // ELK turns a diagram that goes down on its side
  /* What nothing points at keeps the order of the text, and whatever was there before a box opened keeps the order it had. */
  const isLoose = item => !all([item]).some(i => busy.has(i.id));
  const inOrder = items => (old || items.filter(isLoose).length > 1 ? KEEP_ORDER : {});
  const position = (item, i) => { const p = old?.places.get(item.id) ?? (isLoose(item) ? { x: i, y: i } : null); return p && { 'elk.position': `(${p.x},${p.y})` }; };
  const node = (item, i) => {
    if (!item.items) return { id: item.id, ...item.size(narrow), layoutOptions: { ...position(item, i) } };
    const alone = gates && item === graph.items[0] && { ...ALWAYS, 'elk.direction': direction, ...strategy, 'elk.portConstraints': 'FIXED_POS' };
    return {
      id: item.id, children: item.items.map(node),
      layoutOptions: { ...alone, ...SPACING, ...inOrder(item.items), ...position(item, i), 'elk.padding': '[top=40,left=16,bottom=16,right=16]', 'elk.nodeSize.constraints': 'MINIMUM_SIZE', 'elk.nodeSize.minimum': pair(Math.max(item.size(narrow).width, least?.width ?? 0), least?.height ?? 0) },
      ...(alone ? { ports: gates.map(g => ({ id: `gate ${g.arrow}`, width: 0, height: 0, ...g.at, layoutOptions: { 'elk.port.side': g.side } })) } : {}),
    };
  };
  const result = await engine.layout({
    id: '', layoutOptions: { ...ALWAYS, ...SPACING, ...inOrder(graph.items), 'elk.direction': direction, ...strategy, ...(gates ? { 'elk.hierarchyHandling': 'SEPARATE_CHILDREN' } : {}) }, children: graph.items.map(node),
    edges: graph.arrows.map(a => ({ id: a.id, sources: [back.has(a.id) ? a.to : a.from], targets: [back.has(a.id) ? a.from : a.to], labels: a.label ? [{ text: 'label', ...a.label }] : [] })),
  });
  const places = new Map(), routes = new Map();
  (function collect(nodes) { for (const { id, x, y, width, height, children } of nodes) { places.set(id, { x, y, width, height }); if (children) collect(children); } })(result.children);
  for (const { id, sections: [{ startPoint, bendPoints = [], endPoint }], labels } of result.edges) {
    const points = straighten([startPoint, ...bendPoints, endPoint]);
    routes.set(id, { points: back.has(id) ? points.reverse() : points, label: labels?.[0] ? { x: labels[0].x, y: labels[0].y } : null });
  }
  return { places, routes };
}

/** Straightens the lines and adds what is needed to choose. */
function finish(graph, direction, narrow, { places, routes }) {
  const { crossings, bends } = slide(graph, narrow, places, routes);
  return { ...crop(graph, places, routes), narrow, direction, clutter: crossings * CROSSING + bends * BEND };
}

/** Arranges only the inside of the opened box, and makes room for it in the old arrangement. */
async function grow(graph, old, opened) {
  const frame = all(graph.items).find(i => i.id === opened), was = old.places.get(opened), cross = old.direction === 'DOWN' ? 'x' : 'y', size = cross === 'x' ? 'width' : 'height';
  const inside = new Set(all(frame.items).map(i => i.id)), arrows = [], gates = [], found = [];
  for (const a of graph.arrows) {
    const route = old.routes.get(a.id), starts = inside.has(a.from);
    if (!route) arrows.push(a);
    else if (starts || inside.has(a.to)) {
      const p = starts ? route.points[0] : route.points.at(-1), side = touching(was, p), gate = `gate ${a.id}`;
      const inwards = side === 'NORTH' || side === 'WEST'; // ELK reads the inside from the top left, whichever way the arrow points
      gates.push({ arrow: a.id, side, at: { x: side === 'EAST' ? 0 : p.x - was.x, y: side === 'SOUTH' ? 0 : p.y - was.y }, flip: inwards === starts });
      arrows.push({ id: a.id, label: null, from: inwards ? gate : starts ? a.from : a.to, to: inwards ? (starts ? a.from : a.to) : gate });
    }
  }
  const content = async (direction, strategy, back) => {
    const moved = gates.map(g => ({ ...g, at: { ...g.at, [cross]: g.at[cross] + back } }));
    const result = await run({ items: [frame], arrows }, direction, old.narrow, strategy, { gates: moved, least: { width: was.width, height: was.height, [size]: was[size] + back } });
    for (const g of gates) if (g.flip) result.routes.get(g.arrow).points.reverse();
    return result;
  };
  for (const d of ['RIGHT', 'DOWN']) for (const s of STRATEGIES) {
    const first = await content(d, s, 0).catch(() => null);
    if (!first) return found; // ELK can't do an arrow from a frame to what is in it this way, and elkjs no frames in frames
    const more = first.places.get(opened)[size] - was[size];
    for (const back of new Set([0, Math.round(more / 2), Math.round(more)])) {
      const inner = back ? await content(d, s, back) : first;
      for (const l of rooms(old, graph, opened, inner, { x: 0, y: 0, [cross]: back })) found.push(finish(graph, old.direction, old.narrow, l));
    }
  }
  return found;
}

/** Moves everything to the top left corner, because sliding can have moved the outermost line or label. */
function crop(graph, places, routes) {
  const xs = [], ys = [], add = ({ x, y, width = 0, height = 0 }) => { xs.push(x, x + width); ys.push(y, y + height); };
  places.forEach(add);
  for (const a of graph.arrows) { const { points, label } = routes.get(a.id); points.forEach(add); if (label) add({ ...a.label, ...label }); }
  const left = Math.min(...xs) - 1, top = Math.min(...ys) - 1, move = p => ({ ...p, x: p.x - left, y: p.y - top });
  return {
    width: Math.ceil(Math.max(...xs) - left + 1), height: Math.ceil(Math.max(...ys) - top + 1),
    places: new Map([...places].map(([id, p]) => [id, move(p)])), routes: new Map([...routes].map(([id, { points, label }]) => [id, { points: points.map(move), label: label && move(label) }])),
  };
}

/** How many pixels the others moved on average, seen from the opened box. Being pushed right or down by as much as it grew is free. */
function unrest(old, now, opened) {
  const o = old.places.get(opened), n = now.places.get(opened), others = [...old.places].filter(([id]) => id !== opened);
  const moved = (p, q, at, size) => {
    const by = q[at] - n[at] - p[at] + o[at], free = p[at] + p[size] <= o[at] + 1 ? 0 : Math.max(0, n[size] - o[size]);
    return Math.max(0, -by, by - free);
  };
  return others.reduce((sum, [id, p]) => sum + Math.hypot(moved(p, now.places.get(id), 'x', 'width'), moved(p, now.places.get(id), 'y', 'height')), 0) / Math.max(1, others.length);
}

export async function arrange(graph, direction, before) {
  const tries = (d, narrow, old) => Promise.all(STRATEGIES.map(async (s, i) => {
    const l = finish(graph, d, narrow, await run(graph, d, narrow, s, { old }));
    return { ...l, clutter: l.clutter + (i ? OTHER : 0) };
  }));
  const best = (list, price) => list.reduce((a, b) => (price(b) < price(a) ? b : a));
  if (before) return Promise.all(before.layouts.map(async old => { // every width stays the way round it was, even if it has to scroll now
    const { width } = TIERS.find(t => t.name === old.tiers[0]);
    const choices = [...await grow(graph, old, before.opened), ...await tries(old.direction, old.narrow, old)];
    return { ...best(choices, l => cost(l, width) + l.clutter + unrest(old, l, before.opened) * UNREST), tiers: old.tiers };
  }));
  const directions = direction ? [direction.toUpperCase()] : ['RIGHT', 'DOWN'], chosen = new Map();
  const choices = (await Promise.all(directions.flatMap(d => [false, true].map(narrow => tries(d, narrow))))).flat();
  for (const { name, width } of TIERS) {
    const layout = best(choices, l => cost(l, width) + l.clutter);
    chosen.set(layout, [...chosen.get(layout) ?? [], name]);
  }
  return [...chosen].map(([layout, tiers]) => ({ ...layout, tiers }));
}
