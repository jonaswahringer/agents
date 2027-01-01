/* Finds good positions along one axis. It is used twice, along the rows and along the arrows, so all that is known about
   "nice" is in the wishes and all that must hold is in the rules.

   rules    [a, b, gap]                       b is at least gap after a. Always kept.
   wishes   { a, b, lo, hi, mid, bend, pull, centre }
            the distance from b to a should be between lo and hi, and best at mid.
            bend: what it costs to be outside at all, pull: per pixel outside, centre: per square pixel away from mid

   It moves one thing at a time, alone or with everything that is in line with it, pushes what is in the way,
   and keeps the move if the sum of all wishes gets better. */
const outside = (w, d) => (d < w.lo ? w.lo - d : d > w.hi ? d - w.hi : 0);
const cost = (w, d) => { const out = outside(w, d), off = d - w.mid; return (out > 0.5 ? w.bend : 0) + w.pull * out + w.centre * off * off; };

/** count: how many things there are. start: [thing, position] where it is known. Returns all positions. */
export function settle(count, rules, wishes, start = []) {
  const x = new Float64Array(count), { after, before } = needed(count, rules), mine = Array.from(x, () => []);
  for (const w of wishes) { mine[w.a].push(w); mine[w.b].push(w); }
  for (const [i, at] of start) x[i] = at;
  for (const a of after.sorted) for (const [b, gap] of after[a]) x[b] = Math.max(x[b], x[a] + gap);

  const then = new Float64Array(count), queued = new Uint8Array(count); // where things would be after a move
  /** Moves a group and all that is in its way, and says how much better that is. */
  const attempt = (group, by) => {
    then.set(x); queued.fill(0);
    const moved = [...group], next = by > 0 ? after : before, sign = by > 0 ? 1 : -1;
    for (const i of group) { then[i] += by; queued[i] = 1; }
    for (const a of moved) for (const [b, gap] of next[a]) {
      const least = then[a] + sign * gap;
      if ((then[b] - least) * sign >= -1e-6) continue;
      then[b] = least; moved.push(b); queued[b] = 1;
    }
    let gain = 0;
    for (let i = 0; i < count; i++) if (queued[i]) for (const w of mine[i]) {
      if (queued[w.a] && queued[w.b] && w.b === i) continue; // counted at w.a
      gain += cost(w, x[w.a] - x[w.b]) - cost(w, then[w.a] - then[w.b]);
    }
    return gain;
  };
  const inLine = i => {
    const group = new Set([i]);
    for (const j of group) for (const w of mine[j]) if (w.bend && outside(w, x[w.a] - x[w.b]) <= 0.5) group.add(w.a === j ? w.b : w.a);
    return [...group];
  };
  const targets = i => {
    const list = new Set(); let sum = 0, weight = 0;
    for (const w of mine[i]) {
      const base = w.a === i ? x[w.b] : x[w.a], sign = w.a === i ? 1 : -1, d = x[w.a] - x[w.b];
      if (w.pull && outside(w, d)) list.add(base + sign * (d < w.lo ? w.lo : w.hi));
      if (w.centre) { sum += w.centre * (base + sign * w.mid); weight += w.centre; if (w.bend) list.add(base + sign * w.mid); }
    }
    if (weight) list.add(sum / weight);
    if (before[i].length) list.add(Math.max(...before[i].map(([a, gap]) => x[a] + gap)));
    if (after[i].length) list.add(Math.min(...after[i].map(([b, gap]) => x[b] - gap)));
    return list;
  };
  const look = new Uint8Array(count).fill(1); // what may have a better place since something near it moved
  for (let round = 0; round < 60 && look.includes(1); round++) for (let i = 0; i < count; i++) {
    if (!look[i]) continue;
    look[i] = 0;
    let best = 0.001, move; const group = inLine(i);
    for (const to of targets(i)) {
      if (Math.abs(to - x[i]) <= 0.1) continue;
      for (const g of group.length > 1 ? [[i], group] : [group]) { const gain = attempt(g, to - x[i]); if (gain > best) { best = gain; move = then.slice(); } }
    }
    if (!move) continue;
    for (let j = 0; j < count; j++) if (move[j] !== x[j]) {
      x[j] = move[j]; look[j] = 1;
      for (const w of mine[j]) look[w.a] = look[w.b] = 1;
      for (const [k] of [...after[j], ...before[j]]) look[k] = 1;
    }
  }
  return x;
}

/** The rules from both ends, without those that follow from others. */
function needed(count, rules) {
  const into = Array.from({ length: count }, () => new Map()), out = into.map(() => []), sorted = [], waiting = into.map(() => 0);
  for (const [a, b, gap] of rules) { if (!into[b].has(a)) { out[a].push(b); waiting[b]++; } into[b].set(a, Math.max(gap, into[b].get(a) ?? gap)); }
  waiting.forEach((n, i) => { if (!n) sorted.push(i); });
  for (const a of sorted) for (const b of out[a]) if (!--waiting[b]) sorted.push(b);
  if (sorted.length < count) throw new Error('The rules contradict each other');
  const place = new Map(sorted.map((v, i) => [v, i])), after = into.map(() => []), before = into.map(() => []), least = [];
  for (const b of sorted) {
    least[b] = new Float64Array(count).fill(-Infinity); least[b][b] = 0;
    for (const [a, gap] of [...into[b]].sort((p, q) => place.get(q[0]) - place.get(p[0]))) {
      if (least[b][a] >= gap) continue;
      after[a].push([b, gap]); before[b].push([a, gap]);
      for (let i = 0; i < count; i++) if (least[a][i] + gap > least[b][i]) least[b][i] = least[a][i] + gap;
    }
  }
  after.sorted = sorted;
  return { after, before };
}
