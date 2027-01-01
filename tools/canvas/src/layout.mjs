import { ELK } from '../vendor/deps.mjs';

/* Places boxes and arrows. The same diagram is arranged for three widths, because what reads
   left to right on a desktop has to go top to bottom on a phone. */
const TIERS = [{ name: 'l', width: 1040 }, { name: 'm', width: 700 }, { name: 's', width: 344 }];
export const SMALLEST_SCALE = 0.75; // below this, text gets too small, so the picture scrolls instead
const FRAME_PADDING = '[top=40,left=16,bottom=16,right=16]';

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

/**
 * graph.items   [{ id, size(narrow) → {width, height}, items? }], where items makes it a frame
 * graph.arrows  [{ id, from, to, label: {width, height} | null }]
 * Returns the arrangements to draw: [{ tiers, width, height, places: Map id → rect, routes: Map id → {points, label} }]
 */
export async function arrange(graph, direction) {
  const directions = direction ? [direction.toUpperCase()] : ['RIGHT', 'DOWN'];
  const tries = await Promise.all(directions.flatMap(d => [false, true].map(narrow => place(graph, d, narrow))));
  const chosen = new Map();
  for (const tier of TIERS) {
    const best = tries.reduce((a, b) => (cost(b, tier.width) < cost(a, tier.width) ? b : a));
    chosen.set(best, [...chosen.get(best) ?? [], tier.name]);
  }
  return [...chosen].map(([layout, tiers]) => ({ ...layout, tiers }));
}

/** Small is good: text at full size, nothing to scroll, not taller than needed. */
function cost({ width, height, narrow }, room) {
  const scale = Math.max(SMALLEST_SCALE, Math.min(1, room / width));
  const hidden = Math.max(0, width * scale - room) / room;
  return (hidden ? 2 + hidden * 2 : 0) + (1 - scale) * 4 + (height * scale / room) * 0.6 + (narrow ? 0.1 : 0);
}

/** Arrows that run against the ones before them, like the answer to a question. They must not turn the picture around. */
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
  const node = item => ({
    id: item.id,
    ...(item.items
      ? { children: item.items.map(node), // A frame does not take over the spacing of the picture it is in.
        layoutOptions: { ...SPACING, 'elk.padding': FRAME_PADDING, 'elk.nodeSize.constraints': 'MINIMUM_SIZE', 'elk.nodeSize.minimum': `(${item.size(narrow).width},0)` } }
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
