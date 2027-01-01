/* The order in the rows. dagre's is a good start, but it does not know the order the author wrote, and keeps crossings
   that one look would solve. Here each box, frame and arrow has one place among those in the same frame, which counts
   for all rows, so arrows can run straight and frames can't get tangled. */
const CROSSING = 1, THROUGH = 20, AUTHOR = 0.3, DETOUR = 0.02;

/**
 * Sorts the cells of each row, and gives each its number in the row as `i`.
 * links: [[cell, cell]] from one row to a later one. written: id → number, in the order of the text.
 * keep: places from another plan that must stay. Returns the places as `at`, for the next one to keep, and how good the order is as `price`.
 */
export function order(rows, links, written, keep) {
  const groups = new Map(), units = new Map();
  const unit = (key, frame) => {
    if (!units.has(key)) {
      const u = { key, sum: 0, count: 0, low: Infinity, high: 0, written: written.get(key) }, kept = keep?.get(key);
      units.set(key, u); if (!groups.has(frame)) groups.set(frame, []); groups.get(frame).push(u);
      if (kept !== undefined) u.kept = kept;
    }
    return units.get(key);
  };
  rows.forEach(row => row.forEach((c, i) => {
    const own = c.kind === 'left' || c.kind === 'right';
    c.side = c.kind === 'left' ? -1 : c.kind === 'right' ? 1 : 0;
    c.path = [...c.frames.map((f, k) => unit(f, c.frames[k - 1])), ...(own ? [] : [unit(c.kind === 'line' ? `${c.id} in ${c.frames.at(-1)}` : c.id, c.frames.at(-1))])];
    for (const u of c.path) { u.sum += (i + 1) / (row.length + 1); u.count++; u.low = Math.min(u.low, c.rank); u.high = Math.max(u.high, c.rank); }
  }));
  const compare = (a, b) => {
    for (let i = 0; ; i++) {
      const p = a.path[i], q = b.path[i];
      if (p !== q) return p && q ? p.at - q.at : p ? -b.side : a.side;
      if (!p) return a.side - b.side;
    }
  };
  const between = rows.map(() => []), pairs = [];
  for (const l of links) between[l[0].rank].push(l);
  const sides = new Map(); // of frames, as lines that no arrow should cross
  for (const c of rows.flat()) if (c.side) { const key = `${c.side} ${c.id}`, last = sides.get(key); if (last) between[last.rank].push([last, c, THROUGH]); sides.set(key, c); }
  for (const row of rows) {
    row.forEach((a, i) => row.slice(i + 1).forEach(b => {
      const line = a.kind === 'line'; // arrows only count beside others between the same two
      if (line ? a.between !== b.between : b.kind === 'line' || a.kind === 'right' || b.kind === 'right') return;
      const k = a.path.findIndex((u, n) => u !== b.path[n]), [p, q] = [a.path[k], b.path[k]];
      if (p && q) pairs.push((line ? written.get(a.id) < written.get(b.id) : p.written < q.written) ? [p, q] : [q, p]);
    }));
  }
  /** Sorts the rows from `low` to `high` again and returns what the whole order costs. */
  const costs = rows.map(() => 0), prices = between.map(list => list.map(l => l[2] ?? CROSSING)), froms = between.map(list => new Int32Array(list.length)), tos = froms.map(f => f.slice());
  const cost = (low = 0, high = rows.length - 1) => {
    for (let r = low; r <= high; r++) { const row = rows[r].sort(compare); for (let i = 0; i < row.length; i++) row[i].i = i; }
    for (let r = Math.max(0, low - 1); r <= high; r++) {
      const list = between[r], from = froms[r], to = tos[r], price = prices[r]; let sum = 0;
      for (let i = 0; i < list.length; i++) {
        const a = from[i] = list[i][0].i, b = to[i] = list[i][1].i;
        if (price[i] === CROSSING) sum += DETOUR * Math.abs(a - b);
        for (let j = 0; j < i; j++) if ((a - from[j]) * (b - to[j]) < 0) sum += Math.max(price[i], price[j]);
      }
      costs[r] = sum;
    }
    let sum = 0;
    for (const c of costs) sum += c;
    for (const [p, q] of pairs) if (p.at > q.at) sum += AUTHOR;
    return sum;
  };
  const big = links.length > 500; // then one start and two rounds have to do
  const number = list => list.forEach((u, i) => { u.at = i; });
  /** Takes each unit to where it is best, until nothing gets better. */
  const improve = () => {
    let best = cost();
    for (let round = 0, better = true; better && round < (big ? 2 : 8); round++) {
      better = false;
      for (const list of groups.values()) for (const u of [...list]) {
        if (u.kept !== undefined) continue;
        const put = at => { list.splice(list.indexOf(u), 1); list.splice(at, 0, u); number(list); };
        const from = list.indexOf(u); let to = from;
        for (let i = 0; i < list.length; i++) if (i !== from) { put(i); const now = cost(u.low, u.high); if (now < best - 1e-9) { best = now; to = i; better = true; } }
        put(to); cost(u.low, u.high);
      }
    }
    return best;
  };
  const byDagre = u => u.sum / u.count, wanted = new Map();
  for (const u of units.values()) if (u.written !== undefined) wanted.set(u, u.written);
  for (const list of groups.values()) for (const u of list) if (u.written === undefined) { // a line wants to be between what it connects
    const near = links.flatMap(([a, b]) => (a.path.includes(u) ? [b] : b.path.includes(u) ? [a] : [])).map(c => c.path.findLast(p => p.written !== undefined)?.written).filter(n => n !== undefined);
    wanted.set(u, near.length ? near.reduce((a, b) => a + b, 0) / near.length : 0);
  }
  const places = () => new Map([...units.values()].map(u => [u.key, u.at]));
  let best = Infinity, found;
  // Several starts, because one can get stuck. The mixed ones are only for when an arrow still runs through a frame.
  const starts = keep || big ? [byDagre] : [byDagre, u => -byDagre(u), u => wanted.get(u)], mixed = [3, 5, 7, 11, 13, 17].map(k => u => (wanted.get(u) * 10 + 1) * k % 19);
  for (const first of [...starts, ...mixed]) {
    if (mixed.includes(first) && (best < CROSSING || big || (units.size > 60 && best < THROUGH))) break;
    for (const list of groups.values()) {
      list.sort((a, b) => first(a) - first(b));
      if (keep) { const kept = list.filter(u => u.kept !== undefined).sort((a, b) => a.kept - b.kept); let k = 0; list.forEach((u, i) => { if (u.kept !== undefined) list[i] = kept[k++]; }); }
      number(list);
    }
    const now = improve();
    if (now < best - 1e-9) { best = now; found = places(); }
  }
  for (const u of units.values()) u.at = found.get(u.key);
  cost();
  // Which arrow still runs through which frame, because their rows leave no other way.
  const [hit] = between.flatMap(list => list.filter(l => !l[2]).flatMap(([a, b]) => list.filter(([c, d, side]) => side && (a.i - c.i) * (b.i - d.i) < 0).map(([c]) => ({ line: a.kind === 'line' ? a.id : b.id, frame: c.id }))));
  return { at: found, price: best, hit };
}
