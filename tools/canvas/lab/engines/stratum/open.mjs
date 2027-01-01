/* A box becomes a frame, and everything else stays where it was as far as that is possible. */
import { PAD, Plan, SPACE } from './plan.mjs';
import { place } from './place.mjs';
import { untangle } from './lines.mjs';

export function open(graph, { kept, narrow, direction }, id) {
  const frame = find(graph.items, id), plan = new Plan(graph, narrow, direction), own = new Set([...plan.nodes.values()].filter(n => plan.above(n.id).includes(id)).map(n => n.id));
  const inner = graph.arrows.filter(a => own.has(a.from) && own.has(a.to)), content = place(new Plan({ items: [frame], arrows: inner }, narrow, direction));
  const old = new Map(kept.nodes.map(n => [n.id, n])), box = old.get(id), target = content.nodes.get(id);
  for (const n of content.nodes.values()) for (const [axis, to] of [['x', box.x], ['y', box.y]]) if (n !== target) n[axis] += to - target[axis];
  Object.assign(target, { x: box.x, y: box.y, parentId: box.parentId });

  plan.nodes = new Map([...kept.nodes.map(n => [n.id, { ...n }]), ...content.nodes]);
  const came = new Map(kept.chains);
  for (const a of graph.arrows) {
    const chain = came.get(a.id);
    if (!chain) plan.chains.set(a.id, content.chains.get(a.id));
    // The arrow keeps its label and its way, and now ends at what is in the frame.
    else plan.chains.set(a.id, kept.back.includes(a.id) ? [a.to, ...chain.slice(1, -1), a.from] : [a.from, ...chain.slice(1, -1), a.to]);
  }
  plan.back = new Set([...kept.back, ...content.back]);
  plan.order = new Map(kept.order.filter(([key]) => !key.startsWith(`${id} `)));
  plan.bare = new Set(kept.bare);
  plan.link();
  grow(plan, id, box);
  untangle(plan, n => n.id !== id && plan.above(n.id).includes(id), false);
  return plan;
}

const find = (items, id) => { for (const i of items) { const f = i.id === id ? i : i.items && find(i.items, id); if (f) return f; } };

/** Node `id` has become bigger than `was`. Moves its neighbours only as far as they are in the way, then does the same for the frame around it. */
function grow(plan, id, was) {
  const { along, across, long, wide } = plan.axes, node = plan.nodes.get(id), siblings = plan.children.get(node.parentId);
  const before = new Map(siblings.map(n => [n, { ...n, ...(n === node ? was : {}) }]));
  for (const [axis, size, most] of [[along, long, SPACE.rows], [across, wide, SPACE.boxes]]) {
    const list = [...siblings].sort((a, b) => before.get(a)[axis] - before.get(b)[axis]);
    list.forEach((b, i) => {
      const q = before.get(b);
      let least = b[axis];
      for (const a of list.slice(0, i)) {
        const p = before.get(a), space = q[axis] - p[axis] - p[size];
        if (space < 0 || (axis === across && (a[along] + a[long] <= b[along] || b[along] + b[long] <= a[along]))) continue;
        least = Math.max(least, a[axis] + a[size] + Math.min(space, axis === across ? plan.room(a, b) : most));
      }
      plan.move(b, axis, least - b[axis]);
    });
  }
  const frame = plan.nodes.get(node.parentId);
  if (!frame) return;
  const old = { ...frame };
  for (const [axis, size] of [[along, long], [across, wide]]) frame[size] = Math.max(frame[size], ...siblings.map(n => n[axis] + n[size] + PAD - frame[axis]));
  grow(plan, frame.id, old);
}
