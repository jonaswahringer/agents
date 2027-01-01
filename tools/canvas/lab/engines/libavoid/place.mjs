/* Places boxes, frames and labels with ELK (@openedges/elk-layout). Its lines are thrown away, except for two things: where a line
   passes its label (`via`), and nothing else: libavoid draws every line. */
import { createRequire } from 'node:module';
import { backward } from '../../common.mjs';
import { nearest } from './geometry.mjs';

const ELK = createRequire(import.meta.url)('@openedges/elk-layout'), elk = new ELK();
const SPACING = {
  'elk.spacing.nodeNode': '28', 'elk.spacing.edgeNode': '18', 'elk.spacing.edgeEdge': '18', 'elk.spacing.edgeLabel': '10', 'elk.spacing.componentComponent': '36',
  'elk.layered.spacing.nodeNodeBetweenLayers': '36', 'elk.layered.spacing.edgeNodeBetweenLayers': '30', 'elk.layered.spacing.edgeEdgeBetweenLayers': '18',
};
const OPTIONS = {
  'elk.algorithm': 'layered', 'elk.hierarchyHandling': 'INCLUDE_CHILDREN', 'elk.edgeRouting': 'ORTHOGONAL', 'elk.padding': '[top=1,left=1,bottom=1,right=1]', ...SPACING,
  'elk.layered.considerModelOrder.strategy': 'NODES_AND_EDGES', 'elk.layered.nodePlacement.strategy': 'NETWORK_SIMPLEX', 'elk.layered.nodePlacement.favorStraightEdges': 'true',
  'elk.json.shapeCoords': 'ROOT', 'elk.json.edgeCoords': 'ROOT',
};

export async function place(graph, direction, narrow) {
  const back = backward(graph.arrows);
  const node = item => ({ id: item.id, ...(item.items
    ? { children: item.items.map(node), layoutOptions: { ...SPACING, 'elk.padding': '[top=40,left=16,bottom=16,right=16]', 'elk.nodeSize.constraints': 'MINIMUM_SIZE', 'elk.nodeSize.minimum': direction === 'DOWN' ? `(0,${item.size(narrow).width})` : `(${item.size(narrow).width},0)` } }
    : item.size(narrow)) });
  const result = await elk.layout({ id: '', layoutOptions: { ...OPTIONS, 'elk.direction': direction }, children: graph.items.map(node),
    edges: graph.arrows.map(a => ({ id: a.id, sources: [back.has(a.id) ? a.to : a.from], targets: [back.has(a.id) ? a.from : a.to], labels: a.label ? [{ text: 'label', ...a.label }] : [] })) });
  const places = new Map(), labels = new Map();
  (function collect(nodes) { for (const { id, x, y, width, height, children } of nodes) { places.set(id, { x, y, width, height }); if (children) collect(children); } })(result.children);
  for (const { id, sections, labels: [l] = [] } of result.edges) {
    const { startPoint, bendPoints = [], endPoint } = sections[0];
    if (l) labels.set(id, { x: l.x, y: l.y, width: l.width, height: l.height, via: nearest([startPoint, ...bendPoints, endPoint], l) });
  }
  return { places, labels };
}
