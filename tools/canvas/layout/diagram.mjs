/* Places boxes and arrows. This is the only file that knows ELK. */
import { ELK } from '../vendor/deps.mjs';
import { SMALLEST_SCALE, WIDTHS } from './widths.mjs';


const SPACING = {
  'elk.spacing.nodeNode': '28',
  'elk.spacing.edgeNode': '18',
  'elk.spacing.edgeEdge': '18',
  'elk.spacing.edgeLabel': '10',
  'elk.spacing.componentComponent': '36',
  'elk.layered.spacing.nodeNodeBetweenLayers': '36',
  'elk.layered.spacing.edgeNodeBetweenLayers': '30', // room for a tip and a step number before the first bend
  'elk.layered.spacing.edgeEdgeBetweenLayers': '18',
};
const options = direction => ({
  'elk.algorithm': 'layered',
  'elk.direction': direction,
  'elk.hierarchyHandling': 'INCLUDE_CHILDREN',
  'elk.edgeRouting': 'ORTHOGONAL',
  'elk.padding': '[top=1,left=1,bottom=1,right=1]',
  ...SPACING,
  'elk.layered.considerModelOrder.strategy': 'NODES_AND_EDGES',
  'elk.layered.nodePlacement.strategy': 'NETWORK_SIMPLEX',
  'elk.layered.nodePlacement.favorStraightEdges': 'true',
  'elk.json.shapeCoords': 'ROOT',
  'elk.json.edgeCoords': 'ROOT',
});

/** Tries a graph in a few ways and keeps the best for each width. `direction` is right, down, or left open. */
export async function arrange(graph, direction) {
  const directions = direction ? [direction.toUpperCase()] : ['RIGHT', 'DOWN'];
  const tries = await Promise.all(directions.flatMap(d => [false, true].map(narrow => place(graph, d, narrow))));
  const chosen = new Map();
  for (const { name, width } of WIDTHS) {
    const best = tries.reduce((a, b) => (cost(b, width) < cost(a, width) ? b : a));
    chosen.set(best, [...chosen.get(best) ?? [], name]);
  }
  return [...chosen].map(([arrangement, widths]) => ({ ...arrangement, widths }));
}

/** Small is good: text at full size, nothing to scroll, not taller than needed. */
function cost({ width, height, narrow }, room) {
  const scale = Math.max(SMALLEST_SCALE, Math.min(1, room / width));
  const hidden = Math.max(0, width * scale - room) / room;
  return (hidden ? 2 + hidden * 2 : 0) + (1 - scale) * 4 + (height * scale / room) * 0.6 + (narrow ? 0.1 : 0);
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

async function place(graph, direction, narrow) {
  const back = backward(graph.arrows);
  const leastSize = width => (direction === 'DOWN' ? `(0,${width})` : `(${width},0)`); // ELK lays a downward diagram on its side, but not this size.
  const node = item => ({
    id: item.id,
    ...(item.items
      ? { children: item.items.map(node), // A frame does not take over the spacing of the diagram it is in.
        layoutOptions: { ...SPACING, 'elk.padding': `[${Object.entries(item.padding).map(([side, size]) => `${side}=${size}`)}]`, 'elk.nodeSize.constraints': 'MINIMUM_SIZE', 'elk.nodeSize.minimum': leastSize(item.size(narrow).width) } }
      : item.size(narrow)),
  });
  const result = await new ELK().layout({
    id: '', layoutOptions: options(direction), children: graph.items.map(node),
    edges: graph.arrows.map(a => ({ id: a.id, sources: [back.has(a.id) ? a.to : a.from], targets: [back.has(a.id) ? a.from : a.to], labels: a.label ? [{ text: 'label', ...a.label }] : [] })),
  });
  const places = new Map(), routes = new Map();
  (function collect(nodes) {
    for (const { id, x, y, width, height, children } of nodes) { places.set(id, { x, y, width, height }); if (children) collect(children); }
  })(result.children);
  for (const { id, sections, labels } of result.edges) {
    const { startPoint, bendPoints = [], endPoint } = sections[0];
    const points = straighten([startPoint, ...bendPoints, endPoint]);
    routes.set(id, { points: back.has(id) ? points.reverse() : points, label: labels?.[0] ?? null });
  }
  return { width: Math.ceil(result.width), height: Math.ceil(result.height), narrow, places, routes };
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
