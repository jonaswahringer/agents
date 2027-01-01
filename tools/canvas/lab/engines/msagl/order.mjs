/* The order within the layers. MSAGL's own knows neither what the author wrote first nor where a line crosses a frame's border. */
const WISH = 0.1, ROUNDS = 12;

/**
 * rows: [[vertex]], changed in place
 * links: [{ upper, lower, atUpper, atLower }], between neighbouring rows; at… is where it ends on a wide box, 0 to 1
 * wish: vertex → its place in the text, or undefined; pinned: vertex → true when its row is already right
 */
export function order(rows, links, wish, pinned) {
  const x = new Map(), up = new Map(), down = new Map();
  const number = row => row.forEach((v, i) => x.set(v, i)), list = (map, v) => map.get(v) ?? map.set(v, []).get(v);
  rows.forEach(number);
  for (const l of links) { list(down, l.upper).push({ v: l.lower, at: l.atLower }); list(up, l.lower).push({ v: l.upper, at: l.atUpper }); }
  const ends = (map, v) => (map.get(v) ?? []).map(o => x.get(o.v) + o.at * 0.9);
  const crossings = (A, B) => A.reduce((n, a) => n + B.filter(b => a > b + 1e-6).length, 0);

  /** Takes every vertex out of its row and puts it where it costs least. */
  function sift(row) {
    const above = new Map(row.map(v => [v, ends(up, v)])), below = new Map(row.map(v => [v, ends(down, v)]));
    const cost = (a, b) => crossings(above.get(a), above.get(b)) + crossings(below.get(a), below.get(b)) + (wish(a) > wish(b) ? WISH : 0);
    let gain = 0;
    for (const v of [...row]) {
      const from = row.indexOf(v), rest = row.filter(w => w !== v);
      let sum = rest.reduce((n, w) => n + cost(v, w), 0), best = Infinity, to = 0, now = 0;
      for (let i = 0; i <= rest.length; i++) {
        if (i === from) now = sum;
        if (sum < best - 1e-9) { best = sum; to = i; }
        if (i < rest.length) sum += cost(rest[i], v) - cost(v, rest[i]);
      }
      if (best < now - 1e-9) { gain += now - best; rest.splice(to, 0, v); row.splice(0, row.length, ...rest); }
    }
    number(row);
    return gain;
  }
  const free = rows.filter(row => !row.every(pinned));
  for (let round = 0, gain = 1; round < ROUNDS && gain > 0; round++) { gain = 0; for (const row of round % 2 ? [...free].reverse() : free) gain += sift(row); }

  let sum = 0;
  for (const row of rows) row.forEach((a, i) => row.slice(i + 1).forEach(b => { sum += crossings(ends(down, a), ends(down, b)) + (wish(a) > wish(b) ? WISH : 0); }));
  return sum;
}
