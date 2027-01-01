/* The first arrangement: layers, order and frames from the engine, then our own small steps. */
import { layoutCompound } from 'stratum-layout';
import { HEAD, PAD, SPACE } from './plan.mjs';

/** `start` turns the list of nodes (1) or arrows (2) around. The engine then finds another order, sometimes a better one. */
export function place(plan, start = 0) {
  const list = [...plan.nodes.values()];
  if (start === 1) list.reverse();
  const parts = plan.parts.map(({ id, source, target, loop }) => (loop === 'again' ? { id, source: target, target: source } : { id, source, target }));
  if (start === 2) parts.reverse();
  const { nodes, edges } = layoutCompound(list.map(({ id, parentId, width, height }) => ({ id, parentId, width, height })), parts,
    { direction: plan.direction, layering: 'NETWORK_SIMPLEX', spacingNodeNode: SPACE.boxes, spacingBetweenLayers: SPACE.rows, padding: 0, groupPadding: PAD, groupHeaderHeight: HEAD - PAD });
  nodes.forEach(({ x, y, width, height }, i) => Object.assign(list[i], { x, y, width, height }));
  if (start === 2) edges.reverse();
  addVias(plan, edges);
  return plan.settle(2);
}

/** Where the engine's line passes a row of other boxes, a narrow node keeps that place free for it. */
function addVias(plan, edges) {
  const { along, across, long, wide } = plan.axes, right = along === 'x', added = new Map();
  for (const [parentId, children] of plan.children) {
    const rows = [];
    for (const n of [...children].sort((a, b) => a[along] - b[along])) {
      const last = rows.at(-1);
      if (last && n[along] < last.to) { last.to = Math.max(last.to, n[along] + n[long]); last.has.add(n.id); } else rows.push({ from: n[along], to: n[along] + n[long], has: new Set([n.id]) });
    }
    plan.parts.forEach((p, i) => {
      const s = plan.above(p.source), t = plan.above(p.target);
      if (p.loop || (parentId !== undefined && !s.includes(parentId) && !t.includes(parentId))) return;
      const points = [edges[i].sourcePoint, ...edges[i].bends, edges[i].targetPoint].map(([x, y]) => (right ? [x, y] : [y, x]));
      for (const row of rows) {
        if ([...s, ...t].some(id => row.has.has(id))) continue;
        const k = points.findIndex(([a], j) => j && Math.min(a, points[j - 1][0]) <= row.from && Math.max(a, points[j - 1][0]) >= row.to);
        if (k > 0) added.set(p, [...added.get(p) ?? [], { id: `via ${p.id} ${parentId ?? ''} ${row.from}`, parentId, kind: 'via', line: 4, [along]: row.from, [across]: points[k][1] - 4, [long]: row.to - row.from, [wide]: 8 }]);
      }
    });
  }
  for (const [p, vias] of added) {
    vias.sort((a, b) => a[along] - b[along]);
    for (const v of vias) plan.nodes.set(v.id, v);
    plan.chains.set(p.arrow, plan.chains.get(p.arrow).flatMap((id, i, ids) => (id === p.source && ids[i + 1] === p.target ? [id, ...vias.map(v => v.id)] : [id])));
  }
  if (!added.size) return;
  plan.link();
  for (const parentId of [...plan.children.keys()].sort((a, b) => plan.above(b).length - plan.above(a).length)) plan.part(parentId, true);
}
