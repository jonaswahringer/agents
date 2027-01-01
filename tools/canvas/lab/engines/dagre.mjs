/* dagre decides the rows, our own code in engines/dagre/ the rest. */
import { cost, SMALLEST_SCALE, TIERS } from '../common.mjs';
import { makePlan } from './dagre/plan.mjs';
import { place } from './dagre/place.mjs';
export { SMALLEST_SCALE } from '../common.mjs';

/** Each layout also gets `wanted`: how to make its plan again, which the next box that opens starts from. */
export async function arrange(graph, direction, before) {
  if (before) return before.layouts.flatMap(layout => reopen(graph, before, layout));
  const directions = direction ? [direction.toUpperCase()] : ['RIGHT', 'DOWN'], plans = [makePlan(graph)];
  if (plans[0].frames.length) plans.push(makePlan(graph, { whole: true }));
  const draw = (plan, d, narrow) => ({ ...place(plan, d, narrow), narrow, direction: d, plan, wanted: plan.wanted });
  return choose(plans.flatMap(plan => directions.flatMap(d => [false, true].map(narrow => draw(plan, d, narrow)))), TIERS, {
    free: last => draw(freed(graph, last.plan), last.direction, last.narrow),
    narrow: last => { const wanted = lower(last, last.plan); return wanted && draw(makePlan(graph, wanted), directions.at(-1), true); },
  });
}

/** The best try for each width. `free` makes another one when an arrow runs through a frame, `narrow` when it doesn't fit. */
function choose(tries, tiers, { free, narrow }) {
  const chosen = new Map();
  for (const { name, width } of tiers) {
    const price = l => cost(l, width) + l.plan.price * 0.06 + l.through * 10, best = () => tries.reduce((a, b) => (price(b) < price(a) ? b : a));
    for (let i = 0, last = best(); i < 8 && last.width * SMALLEST_SCALE > width && last.plan.boxes.size < 40; i++) {
      last = narrow(last); if (!last) break;
      tries.push(last);
    }
    for (let i = 0; i < 2 && best().through; i++) tries.push(free(best()));
    chosen.set(best(), [...chosen.get(best()) ?? [], name]);
  }
  return [...chosen].map(([{ plan, through, ...layout }, names]) => ({ ...layout, tiers: names }));
}

/** While an arrow runs through a frame: puts that frame above or below one of its ends, or turns one of the arrows around. */
function freed(graph, plan) {
  const pairs = (list, others) => list.flatMap(p => others.map(q => [p, q]));
  for (let i = 0; i < 3 && plan.hit; i++) {
    const { below = [], turned = [] } = plan.wanted, { from, to } = plan.ways.find(w => w.arrow.id === plan.hit.line), [a, b, frame] = [from, to, plan.hit.frame].map(plan.leaves);
    const near = plan.ways.filter(w => !w.inner && [w.from, w.to].some(id => frame.includes(id) || a.includes(id) || b.includes(id)));
    const best = list => list.map(more => makePlan(graph, { ...plan.wanted, ...more })).reduce((p, q) => (q.price < p.price ? q : p), plan);
    let next = best([pairs(frame, a), pairs(frame, b), pairs(a, frame), pairs(b, frame)].map(more => ({ below: [...below, ...more] })));
    if (next.hit) next = [next, best(near.map(w => ({ turned: [...turned, w.arrow.id] })))].reduce((p, q) => (q.price < p.price ? q : p));
    if (next === plan) break;
    plan = next;
  }
  return plan;
}

/** The last box of the widest row goes further down. */
function lower({ places }, plan, may = () => true) {
  const wide = row => row.reduce((sum, c) => sum + places.get(c.id).width, 0);
  const row = plan.rows.map(r => r.filter(c => c.kind === 'box' && may(c))).filter(r => r.length > 1).sort((a, b) => wide(b) - wide(a))[0];
  return row && { ...plan.wanted, below: [...plan.wanted.below ?? [], [row[0].id, row.at(-1).id]] };
}

/** The same diagram with one box opened: same rows, same order, same places, and new rows only for what is in the box. */
function reopen(graph, { opened, graph: closed }, { places, tiers, direction, narrow, wanted }) {
  const old = makePlan(closed, wanted), rank = ranksOf(old), first = rank.get(opened), isInside = c => c.id === opened || c.frames.includes(opened);
  const turn = (x, y) => (direction === 'DOWN' ? [x, y] : [y, x]);
  const hold = { around: opened, places: new Map([...places].map(([id, p]) => [id, { ...turn(p.x, p.y), end: turn(p.x + p.width, p.y + p.height) }])) };
  const draw = fresh => {
    const inner = ranksOf(fresh), start = inner.get(`top ${opened}`), grew = inner.get(`bottom ${opened}`) - start;
    const ranks = new Map([...rank].map(([key, r]) => [key, r > first ? r + grew : r]));
    for (const c of fresh.all.flat()) if (keyOf(c) && isInside(c)) ranks.set(keyOf(c), first + c.rank - start);
    const plan = makePlan(graph, { ranks, order: old.at });
    return { ...place(plan, direction, narrow, hold), direction, narrow, plan, fresh, wanted: plan.wanted };
  };
  return choose([draw(makePlan(graph))], TIERS.filter(t => tiers.includes(t.name)), {
    free: last => { // gives up the old order, and then the old rows
      const plan = last.plan.wanted.order ? makePlan(graph, { ranks: last.plan.wanted.ranks }) : freed(graph, makePlan(graph, wanted.ranks ? {} : wanted));
      return { ...last, ...place(plan, direction, narrow, hold), plan, wanted: plan.wanted };
    },
    narrow: last => { const next = direction === 'DOWN' && lower(last, last.fresh, isInside); return next && draw(makePlan(graph, next)); },
  }).map(({ fresh, ...layout }) => layout);
}
const keyOf = c => c.point ?? (c.kind === 'box' ? c.id : c.kind === 'top' || c.kind === 'bottom' ? `${c.kind} ${c.id}` : null);
const ranksOf = plan => new Map(plan.all.flat().filter(keyOf).map(c => [keyOf(c), c.rank]));
