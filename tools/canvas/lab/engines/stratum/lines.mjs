/* Lines from the engine, how good they are, and a search for better ones. */
import { routeEdges } from 'stratum-layout';
import { SPACE } from './plan.mjs';

/** In pixels of extra length, about. A line on a line is worse than a crossing, and a border hides a line too. */
const COST = { sameLine: 200, crossing: 100, border: 60, title: 120, bend: 12, length: 0.05, order: 30, width: 0.5 };
/** Changes to try at most. Diagrams with more nodes than `full` get fewer, because each one takes longer. */
const TRIES = 300, FULL = 40, ROUNDS = 4;

export function route(plan) {
  const boxes = [...plan.nodes.values()];
  // Titles are boxes for the engine, unless they take nearly the whole width of their frame.
  for (const n of plan.nodes.values()) if (n.kind === 'frame' && n.title < n.width * 0.8 && !plan.bare.has(n.id)) boxes.push({ id: `title ${n.id}`, parentId: n.id, x: n.x + 12, y: n.y + 12, width: n.title - 24, height: 10 });
  const { edges } = routeEdges(boxes, plan.parts, { direction: plan.direction, spacingEdgeNode: SPACE.lines });
  return plan.parts.map((p, i) => ({ part: p, points: [edges[i].sourcePoint, ...edges[i].bends, edges[i].targetPoint] }));
}

/** How hard the lines are to read: what crosses, what lies on top of each other, bends and length. `blame` gets the nodes of bad ones. */
export function score(plan, blame) {
  const segments = [], { along, across, long, wide } = plan.axes;
  const all = [...plan.nodes.values()];
  let sum = (Math.max(...all.map(n => n[across] + n[wide])) - Math.min(...all.map(n => n[across]))) * COST.width;
  // Two neighbours in another order than the author wrote them.
  for (const list of plan.children.values()) list.forEach((a, i) => { for (const b of list.slice(i + 1)) if (a.rank < b.rank && a[across] > b[across] && a[along] < b[along] + b[long] && b[along] < a[along] + a[long]) sum += COST.order; });
  for (const { part, points } of route(plan)) {
    sum += (points.length - 2) * COST.bend;
    for (let i = 1; i < points.length; i++) {
      const [x, y] = points[i - 1], [u, v] = points[i];
      sum += (Math.abs(x - u) + Math.abs(y - v)) * COST.length;
      if (x !== u || y !== v) segments.push({ part, flat: y === v, l: Math.min(x, u), r: Math.max(x, u), t: Math.min(y, v), b: Math.max(y, v) });
    }
  }
  sum += plan.bare.size * COST.title;
  // A line on the border of a frame cannot be seen.
  for (const f of all) if (f.kind === 'frame') for (const s of segments) {
    const on = s.flat ? [f.y, f.y + f.height].some(y => Math.abs(y - s.t) < 5) && Math.min(s.r, f.x + f.width) - Math.max(s.l, f.x) : [f.x, f.x + f.width].some(x => Math.abs(x - s.l) < 5) && Math.min(s.b, f.y + f.height) - Math.max(s.t, f.y);
    if (on > 12) { sum += COST.border; blame?.add(s.part.source).add(s.part.target).add(s.part.arrow); }
  }
  for (let i = 0; i < segments.length; i++) for (let j = 0; j < i; j++) {
    const s = segments[i], q = segments[j];
    if (s.part.arrow === q.part.arrow || s.l > q.r + 3 || q.l > s.r + 3 || s.t > q.b + 3 || q.t > s.b + 3) continue;
    const bad = s.flat !== q.flat ? (s.l < q.r && q.l < s.r && s.t < q.b && q.t < s.b ? COST.crossing : 0) : Math.max(Math.min(s.r, q.r) - Math.max(s.l, q.l), Math.min(s.b, q.b) - Math.max(s.t, q.t)) > 2 ? COST.sameLine : 0;
    sum += bad;
    if (bad && blame) for (const { part } of [s, q]) blame.add(part.source).add(part.target).add(part.arrow);
  }
  return sum;
}

/**
 * Routing takes well under a millisecond, so this tries what a person would, and keeps what makes the drawing better: swap two ends on
 * a box, lead a long arrow around the outside, swap two neighbours. Only nodes that are `free` may move.
 */
export function untangle(plan, free = () => true, movable = true) {
  const { across, along, long, wide } = plan.axes;
  const save = () => ({ bare: plan.bare, order: new Map(plan.order), chains: new Map(plan.chains), nodes: [...plan.nodes.values()].map(n => [n, n[across]]) });
  const load = s => { plan.bare = s.bare; plan.order = s.order; plan.chains = s.chains; plan.nodes = new Map(s.nodes.map(([n, at]) => { n[across] = at; return [n.id, n]; })); };
  let blame = new Set(), best = score(plan.spread(), blame);
  let left = TRIES * Math.min(1, FULL / plan.nodes.size);
  const attempt = change => {
    if (left-- <= 0) return false;
    const before = save(), did = change(), linked = did === 'link';
    if (linked) plan.link();
    const now = did === 'no room' ? Infinity : score(plan.spread());
    if (now < best - 1) { best = now; return true; }
    load(before);
    if (linked) plan.link();
    plan.spread();
    return false;
  };
  const again = () => plan.settle(1, free);
  for (let round = 0; round < ROUNDS && blame.size; round++) {
    const was = best;
    for (const key of [...plan.sides.keys()]) if (blame.has(key.slice(0, key.lastIndexOf(' '))) && !key.startsWith('label ')) for (let i = 1; i < plan.sides.get(key)?.length; i++) {
      if (!plan.sides.get(key).slice(i - 1, i + 1).some(q => blame.has(q.arrow))) continue;
      const turn = () => { const ids = plan.sides.get(key).map(q => q.id); [ids[i - 1], ids[i]] = [ids[i], ids[i - 1]]; plan.order.set(key, ids); };
      attempt(turn) || attempt(() => { turn(); again(); });
    }
    for (const n of [...plan.nodes.values()]) if (n.kind === 'frame' && !plan.bare.has(n.id)) attempt(() => { plan.bare = new Set([...plan.bare, n.id]); });
    // All of a long arrow around the outside.
    if (movable) for (const [arrow, ids] of [...plan.chains]) if (blame.has(arrow) && ids.some(i => i.startsWith('via '))) for (const after of [true, false]) attempt(() => {
      for (const id of ids.slice(1, -1)) {
        const n = plan.nodes.get(id), row = plan.row(n);
        if (row.length) plan.move(n, across, (after ? Math.max(...row.map(o => o[across] + o[wide] + plan.room(o, n))) : Math.min(...row.map(o => o[across] - plan.room(n, o))) - n[wide]) - n[across]);
        if (!plan.part(n.parentId)) return 'no room';
      }
      plan.order.clear(); again();
    });
    for (const a of [...plan.nodes.values()]) if (blame.has(a.id) && plan.nodes.has(a.id)) {
      if (a.kind === 'via' && attempt(() => { for (const [arrow, ids] of plan.chains) if (ids.includes(a.id)) plan.chains.set(arrow, ids.filter(i => i !== a.id)); plan.nodes.delete(a.id); return 'link'; })) continue;
      if (!free(a)) continue;
      if (a.line !== undefined) for (const by of [12, -12]) attempt(() => { plan.move(a, across, by); return plan.part(a.parentId) ? null : 'no room'; });
      const row = plan.row(a).filter(free).sort((p, q) => p[across] - q[across]), here = row.filter(o => o[across] < a[across]).length;
      for (let at = 0; at <= row.length; at++) if (Math.abs(at - here) === 1 && attempt(() => {
        let next = Math.min(a[across], row[0][across]), last;
        for (const n of row.toSpliced(at, 0, a)) { plan.move(n, across, next + (last ? plan.room(last, n) : 0) - n[across]); next = n[across] + n[wide]; last = n; }
        if (!plan.part(a.parentId)) return 'no room';
        plan.order.clear(); again();
      })) break;
    }
    blame = new Set(); best = score(plan, blame);
    if (best > was - 1) break;
  }
  return best;
}
