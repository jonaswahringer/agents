/* Stratum (stratum-layout) through its own interface. `layoutCompound` decides rows, order and frames, `routeEdges` draws the lines.
   Our own code in stratum/ makes labels a node on the way of their arrow, slides boxes until lines are straight, tries small changes
   and lets the engine draw again after each, and makes room in the old arrangement when a box opens. */
import { initStratum } from 'stratum-layout';
import { choose, straighten } from '../common.mjs';
import { Plan } from './stratum/plan.mjs';
import { place } from './stratum/place.mjs';
import { route, untangle } from './stratum/lines.mjs';
import { open } from './stratum/open.mjs';
export { SMALLEST_SCALE } from '../common.mjs';
await initStratum();

/** Puts the parts of every arrow together, and everything to the top left. */
function finish(graph, plan) {
  const right = plan.direction === 'RIGHT', places = new Map(), routes = new Map(), lines = new Map();
  for (const { part, points } of route(plan)) lines.set(part.arrow, [...lines.get(part.arrow) ?? [], ...points.map(([x, y]) => ({ x, y }))]);
  const all = [...plan.nodes.values(), ...[...lines.values()].flat()], left = 1 - Math.min(...all.map(s => s.x)), top = 1 - Math.min(...all.map(s => s.y));
  for (const s of all) { s.x += left; s.y += top; }
  for (const { id, x, y, width, height, kind } of plan.nodes.values()) if (kind === 'box' || kind === 'frame') places.set(id, { x, y, width, height });
  for (const a of graph.arrows) {
    const label = a.label && plan.nodes.get(`label ${a.id}`);
    const points = straighten(lines.get(a.id)).filter((p, i, l) => !l[i - 1] || !l[i + 1] || !((l[i - 1].x === p.x && p.x === l[i + 1].x) || (l[i - 1].y === p.y && p.y === l[i + 1].y)));
    if (plan.back.has(a.id)) points.reverse();
    // The left and right ends of a choice are tips, so the line goes on until it meets them.
    if (right) for (const [id, p] of [[a.from, points[0]], [a.to, points.at(-1)]]) {
      const n = plan.nodes.get(id), off = n.tips ? 16 * Math.abs(p.y - n.y - n.height / 2) / (n.height / 2) : 0;
      p.x += p.x < n.x + n.width / 2 ? off : -off;
    }
    routes.set(a.id, { points, label: label ? { x: label.x + (right === label.loop ? 8 : 0), y: label.y + (!right && label.loop ? 8 : 0) } : null });
  }
  return { width: Math.ceil(Math.max(...all.map(s => s.x + (s.width ?? 0))) + 1), height: Math.ceil(Math.max(...all.map(s => s.y + (s.height ?? 0))) + 1), places, routes, narrow: plan.narrow, direction: plan.direction, kept: plan.keep() };
}

/** Before the lines are drawn, enough to choose between directions. */
const size = plan => {
  const list = [...plan.nodes.values()], span = (at, long) => Math.max(...list.map(n => n[at] + n[long])) - Math.min(...list.map(n => n[at])) + 2;
  return { plan, narrow: plan.narrow, width: span('x', 'width'), height: span('y', 'height') };
};

export async function arrange(graph, direction, before) {
  // Every width keeps its arrangement, so that nothing jumps.
  if (before) return before.layouts.map(l => ({ ...finish(graph, open(graph, l, before.opened)), tiers: l.tiers }));
  const ways = direction ? [direction.toUpperCase()] : ['RIGHT', 'DOWN'];
  const tries = ways.flatMap(way => [false, true].map(narrow => size(place(new Plan(graph, narrow, way)))));
  return choose(tries).map(({ plan, tiers }) => {
    const starts = [plan, ...[1, 2].map(start => place(new Plan(graph, plan.narrow, plan.direction), start))];
    const costs = starts.map(p => untangle(p) + 0.3 * size(p).height);
    return { ...finish(graph, starts[costs.indexOf(Math.min(...costs))]), tiers };
  });
}
