/* ELK's options and answers as canvas uses them today, for every engine that speaks ELK's JSON.
   One difference to src/layout.mjs: ELK turns a downward diagram on its side, so there the least width of a frame has to be given
   as its height. Canvas fixes the same in pull request #102. */
import { arrangeWith, backward, straighten } from '../common.mjs';

const SPACING = {
  'elk.spacing.nodeNode': '28', 'elk.spacing.edgeNode': '18', 'elk.spacing.edgeEdge': '18', 'elk.spacing.edgeLabel': '10', 'elk.spacing.componentComponent': '36',
  'elk.layered.spacing.nodeNodeBetweenLayers': '36', 'elk.layered.spacing.edgeNodeBetweenLayers': '30', 'elk.layered.spacing.edgeEdgeBetweenLayers': '18',
};
const options = direction => ({
  'elk.algorithm': 'layered', 'elk.direction': direction, 'elk.hierarchyHandling': 'INCLUDE_CHILDREN', 'elk.edgeRouting': 'ORTHOGONAL',
  'elk.padding': '[top=1,left=1,bottom=1,right=1]', ...SPACING, 'elk.layered.considerModelOrder.strategy': 'NODES_AND_EDGES',
  'elk.layered.nodePlacement.strategy': 'NETWORK_SIMPLEX', 'elk.layered.nodePlacement.favorStraightEdges': 'true', 'elk.json.shapeCoords': 'ROOT', 'elk.json.edgeCoords': 'ROOT',
});

/** layout: an ELK graph in, the same with positions out. extra: more options for the whole diagram. */
export const elkLike = (layout, extra = {}) => arrangeWith(async (graph, direction, narrow) => {
  const back = backward(graph.arrows);
  const node = item => ({ id: item.id, ...(item.items
    ? { children: item.items.map(node), layoutOptions: { ...SPACING, 'elk.padding': '[top=40,left=16,bottom=16,right=16]', 'elk.nodeSize.constraints': 'MINIMUM_SIZE', 'elk.nodeSize.minimum': direction === 'DOWN' ? `(0,${item.size(narrow).width})` : `(${item.size(narrow).width},0)` } }
    : item.size(narrow)) });
  const result = await layout({ id: '', layoutOptions: { ...options(direction), ...extra }, children: graph.items.map(node),
    edges: graph.arrows.map(a => ({ id: a.id, sources: [back.has(a.id) ? a.to : a.from], targets: [back.has(a.id) ? a.from : a.to], labels: a.label ? [{ text: 'label', ...a.label }] : [] })) });
  const places = new Map(), routes = new Map();
  (function collect(nodes) { for (const { id, x, y, width, height, children } of nodes) { places.set(id, { x, y, width, height }); if (children) collect(children); } })(result.children);
  for (const { id, sections, labels } of result.edges) {
    const { startPoint, bendPoints = [], endPoint } = sections[0], points = straighten([startPoint, ...bendPoints, endPoint]);
    routes.set(id, { points: back.has(id) ? points.reverse() : points, label: labels?.[0] ?? null });
  }
  return { width: Math.ceil(result.width), height: Math.ceil(result.height), places, routes };
});
