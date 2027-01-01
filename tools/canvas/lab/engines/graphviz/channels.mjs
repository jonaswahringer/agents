/* Right-angled lines between two neighbouring ranks. Each piece goes from `a` at the top to `b` at the bottom; if they differ it
   needs a horizontal track. Finds the order of tracks with the fewest crossings in which no two pieces lie on each other. */
const NEAR = 10; // closer than this, two lines look like one
const span = p => [Math.min(p.a, p.b), Math.max(p.a, p.b)];
const between = (x, [lo, hi]) => x > lo + 0.5 && x < hi - 0.5;
/** What it costs when `p` has its track above the one of `q`. */
function above(p, q) {
  const clash = p.before === q || (Math.abs(q.a - p.b) < NEAR && q.arrow !== p.arrow);
  return (between(q.a, span(p)) ? 1 : 0) + (between(p.b, span(q)) ? 1 : 0) + (clash ? 1000 : 0);
}

/** The order of tracks, from the top: takes one out and puts it where it costs least, until nothing gets better. */
function ordered(bent) {
  const order = [...bent].sort((p, q) => (p.a + p.b) - (q.a + q.b));
  for (let round = 0, moved = true; moved && round < 12; round++) {
    moved = false;
    for (const p of bent) {
      const at = order.indexOf(p), others = order.filter(o => o !== p);
      let now = others.reduce((n, o) => n + above(p, o), 0), best = 0, cost = now, costAt = at ? Infinity : now;
      others.forEach((o, i) => { now += above(o, p) - above(p, o); if (now < cost) { cost = now; best = i + 1; } if (i + 1 === at) costAt = now; });
      if (cost < costAt) { order.splice(0, order.length, ...others.slice(0, best), p, ...others.slice(best)); moved = true; }
    }
  }
  return order;
}

/**
 * Gives every piece with a bend its `steps`: [{ track, to }], where track 0 is the topmost. Nearly always that is one.
 * Two lines that change places need a way around each other, so one of them gets two. Returns how many tracks and crossings there are.
 */
export function tracks(pieces) {
  const straight = pieces.filter(p => Math.abs(p.a - p.b) <= 0.5);
  let bent = pieces.filter(p => Math.abs(p.a - p.b) > 0.5).map(piece => ({ piece, arrow: piece.arrow, a: piece.a, b: piece.b })), order;
  for (let tries = 0; tries < 6; tries++) {
    order = ordered(bent);
    const stuck = order.find((p, i) => order.slice(0, i).some(q => above(q, p) >= 1000));
    if (!stuck) break;
    const taken = bent.flatMap(p => [p.a, p.b]).concat(straight.map(p => p.a)), [lo, hi] = span(stuck), free = [lo - 18, hi + 18, (lo + hi) / 2, lo - 30, hi + 30].find(x => taken.every(t => Math.abs(t - x) >= NEAR)) ?? hi + 42;
    const first = { ...stuck, b: free }, second = { ...stuck, a: free, before: first };
    for (const p of bent) if (p.before === stuck) p.before = second;
    bent = bent.flatMap(p => (p === stuck ? [first, second] : [p]));
  }
  let crossings = 0, count = 0;
  for (const p of pieces) p.steps = [];
  order.forEach((p, i) => {
    const [lo, hi] = span(p);
    p.track = 0;
    for (const q of order.slice(0, i)) {
      const [from, to] = span(q);
      if (lo < to + NEAR && from < hi + NEAR) p.track = Math.max(p.track, q.track + 1);
      crossings += above(q, p) % 1000;
    }
    p.piece.steps.push({ track: p.track, to: p.b });
    count = Math.max(count, p.track + 1);
    crossings += straight.filter(s => between(s.a, [lo, hi])).length;
  });
  return { count, crossings };
}

/** Places for lines on one side of a box: as close to what they want as `gap` and the corners allow, in the same order. */
export function spread(wants, lo, hi, gap) {
  const step = Math.min(gap, wants.length > 1 ? (hi - lo) / (wants.length - 1) : 0), groups = [];
  wants.forEach((want, i) => {
    groups.push({ sum: want - i * step, n: 1 });
    while (groups.length > 1 && groups.at(-2).sum / groups.at(-2).n >= groups.at(-1).sum / groups.at(-1).n) { const last = groups.pop(); groups.at(-1).sum += last.sum; groups.at(-1).n += last.n; }
  });
  const most = hi - (wants.length - 1) * step;
  return groups.flatMap(g => Array(g.n).fill(Math.max(lo, Math.min(most, g.sum / g.n)))).map((at, i) => at + i * step);
}
