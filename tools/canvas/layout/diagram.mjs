/* Places boxes and arrows. This is the only file that knows ELK.
   Tries a few strategies, makes the lines straighter, and takes the best for each width. */
import { ELK } from '../vendor/deps.mjs';
import { all, slide } from './lines.mjs';
import { nameBefore, rooms, touching } from './room.mjs';
import { SMALLEST_SCALE, WIDTHS } from './widths.mjs';

const engine = new ELK();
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
const CROSSING = 0.06, BEND = 0.01, TITLE = 0.3, UNREST = 0.01; // for one crossing, one bend, one line through a title, one pixel of `unrest`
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
      layoutOptions: { ...alone, ...SPACING, ...inOrder(item.items), ...position(item, i), 'elk.padding': `[${Object.entries(item.size(narrow).padding).map(([side, size]) => `${side}=${size}`)}]`, 'elk.nodeSize.constraints': 'MINIMUM_SIZE', 'elk.nodeSize.minimum': pair(Math.max(item.size(narrow).width, least?.width ?? 0), least?.height ?? 0) },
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
  const { crossings, bends, titles } = slide(graph, narrow, places, routes);
  return { ...crop(graph, places, routes), narrow, direction, clutter: crossings * CROSSING + bends * BEND + titles * TITLE };
}

/** The graph with what is in the opened box to the right of its title and not below it, so that no arrow from above runs through the title. */
function besideTitle(graph, opened) {
  const change = item => (item.id === opened ? { ...item, size: narrow => {
    const size = item.size(narrow), { left, right } = size.padding;
    return { ...size, padding: { top: right, right, bottom: right, left: Math.max(left, ...size.words.map(([, to]) => to + right)) } };
  } } : item.items ? { ...item, items: item.items.map(change) } : item);
  return { ...graph, items: graph.items.map(change) };
}

/** Arranges only the inside of the opened box, and makes room for it in the old arrangement. */
async function grow(graph, before, old) {
  const { opened } = before;
  const frame = all(graph.items).find(i => i.id === opened), was = old.places.get(opened), cross = old.direction === 'DOWN' ? 'x' : 'y', size = cross === 'x' ? 'width' : 'height';
  const inside = new Set(all(frame.items).map(i => i.id)), arrows = [], gates = [], found = [];
  for (const a of graph.arrows) {
    const route = old.routes.get(nameBefore(a, old)), starts = inside.has(a.from);
    if (!route) arrows.push(a);
    else if (starts || inside.has(a.to)) {
      const p = starts ? route.points[0] : route.points.at(-1), side = touching(was, p), gate = `gate ${a.id}`;
      const inwards = side === 'NORTH' || side === 'WEST'; // ELK reads the inside from the top left, whichever way the arrow points
      gates.push({ arrow: a.id, side, at: { x: side === 'EAST' ? 0 : p.x - was.x, y: side === 'SOUTH' ? 0 : p.y - was.y }, flip: inwards === starts });
      arrows.push({ id: a.id, label: null, from: inwards ? gate : starts ? a.from : a.to, to: inwards ? (starts ? a.from : a.to) : gate });
    }
  }
  // An arrow that comes in from above should not run through the words of the box.
  const past = Math.max(...frame.size(old.narrow).words.map(([, to]) => to)) + 16 - Math.min(...gates.filter(g => g.side === 'NORTH').map(g => g.at.x));
  // If the box can't grow to the left, such arrows step aside just before it.
  const { words } = frame.size(old.narrow), aside = new Map(gates.filter(g => g.side === 'NORTH' && words.some(([from, to]) => g.at.x > from - 6 && g.at.x < to + 6))
    .sort((a, b) => a.at.x - b.at.x).map((g, i) => [g.arrow, { x: Math.max(...words.map(([, to]) => to)) + 16 + i * 16, before: 14 + i * 12 }]));
  const content = async (direction, strategy, back, aside = new Map()) => {
    const moved = gates.map(g => ({ ...g, at: aside.has(g.arrow) ? { ...g.at, x: aside.get(g.arrow).x } : { ...g.at, [cross]: g.at[cross] + back } }));
    const result = await run({ items: [frame], arrows }, direction, old.narrow, strategy, { gates: moved, least: { width: Math.max(was.width, ...[...aside.values()].map(a => a.x + 16)), height: was.height, [size]: was[size] + back } });
    for (const g of gates) if (g.flip) result.routes.get(g.arrow).points.reverse();
    return result;
  };
  for (const d of frame.direction ? [frame.direction.toUpperCase()] : ['RIGHT', 'DOWN']) for (const s of STRATEGIES) {
    const first = await content(d, s, 0).catch(() => null);
    if (!first) return found; // ELK can't do an arrow from a frame to what is in it this way, and elkjs no frames in frames
    const more = first.places.get(opened)[size] - was[size];
    for (const back of new Set([0, Math.round(more / 2), Math.round(more), ...(past > 0 && past < more ? [Math.round(past)] : [])])) {
      const inner = back ? await content(d, s, back) : first;
      for (const l of rooms({ graph: before.graph, arrangement: old }, graph, opened, inner, { x: 0, y: 0, [cross]: back })) found.push(finish(graph, old.direction, old.narrow, l));
    }
    if (aside.size) for (const l of rooms({ graph: before.graph, arrangement: old }, graph, opened, await content(d, s, 0, aside), { x: 0, y: 0 }, aside)) found.push(finish(graph, old.direction, old.narrow, l));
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

/**
 * How many pixels the others moved on average, seen from the opened box. Being pushed right or down by as much as it grew is free.
 * The page keeps the top of the box where it was, but centres the diagram, so from left to right the calmest way to look at it counts.
 */
function unrest(old, now, opened) {
  const o = old.places.get(opened), n = now.places.get(opened), others = [...old.places].filter(([id]) => id !== opened), grown = Math.max(0, n.width - o.width);
  const moved = (p, q, at, size, shift) => {
    const by = q[at] - n[at] - p[at] + o[at] - shift, free = p[at] + p[size] <= o[at] + 1 ? 0 : Math.max(0, n[size] - o[size]);
    return Math.max(0, -by, by - free);
  };
  const seen = shift => others.reduce((sum, [id, p]) => sum + Math.hypot(moved(p, now.places.get(id), 'x', 'width', shift), moved(p, now.places.get(id), 'y', 'height', 0)), 0);
  return Math.min(...[0, grown / 2, grown].map(seen)) / Math.max(1, others.length);
}

/** Small is good: text at full size, nothing to scroll, not taller than needed. */
function cost({ width, height, narrow, clutter }, room) {
  const scale = Math.max(SMALLEST_SCALE, Math.min(1, room / width));
  const hidden = Math.max(0, width * scale - room) / room;
  return (hidden ? 2 + hidden * 2 : 0) + (1 - scale) * 4 + (height * scale / room) * 0.6 + (narrow ? 0.1 : 0) + clutter;
}

/** See widths.mjs for what goes in and what comes out. */
export async function arrange(graph, direction, before) {
  const tries = (d, narrow, old, asked = graph) => Promise.all(STRATEGIES.map(async (s, i) => {
    const found = finish(graph, d, narrow, await run(asked, d, narrow, s, { old }));
    return { ...found, clutter: found.clutter + (i ? OTHER : 0) };
  }));
  /** The best for each width, which can be the same one. */
  const choose = (choices, names, price) => {
    const chosen = new Map();
    for (const { name, width } of WIDTHS.filter(w => names.includes(w.name))) {
      const best = choices.reduce((a, b) => (price(b, width) < price(a, width) ? b : a));
      chosen.set(best, [...chosen.get(best) ?? [], name]);
    }
    return [...chosen].map(([arrangement, widths]) => ({ ...arrangement, widths }));
  };
  if (before) return (await Promise.all(before.arrangements.map(async old => { // every width stays the way round it was, even if it has to scroll now
    const choices = [...await grow(graph, before, old), ...await tries(old.direction, old.narrow, old), ...await tries(old.direction, old.narrow, old, besideTitle(graph, before.opened))];
    return choose(choices, old.widths, (a, width) => cost(a, width) + unrest(old, a, before.opened) * UNREST);
  }))).flat();
  const directions = direction ? [direction.toUpperCase()] : ['RIGHT', 'DOWN'];
  return choose((await Promise.all(directions.flatMap(d => [false, true].map(narrow => tries(d, narrow))))).flat(), WIDTHS.map(w => w.name), cost);
}

/** Arrows that run against the ones before them, like the answer to a question. They must not turn the diagram around. */
function backward(arrows) {
  const next = new Map(), back = new Set();
  const reaches = (from, to, seen = new Set()) => from === to || (!seen.has(from) && (seen.add(from), (next.get(from) ?? []).some(n => reaches(n, to, seen))));
  for (const { id, from, to } of arrows) {
    if (from !== to && reaches(to, from)) back.add(id);
    else next.set(from, [...next.get(from) ?? [], to]);
  }
  return back;
}

/** Takes out steps of less than two pixels, which come from rounding and look like a mistake. */
function straighten([first, ...others]) {
  const points = [first];
  for (const p of others) {
    const last = points.at(-1);
    points.push({ x: Math.abs(p.x - last.x) < 2 ? last.x : p.x, y: Math.abs(p.y - last.y) < 2 ? last.y : p.y });
  }
  return points;
}
