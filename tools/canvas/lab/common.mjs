/* What every engine needs around it, taken over from src/layout.mjs: three widths, four tries, and the choice between them. */
export const TIERS = [{ name: 'l', width: 1040 }, { name: 'm', width: 700 }, { name: 's', width: 344 }];
export const SMALLEST_SCALE = 0.75;

/** Small is good: text at full size, nothing to scroll, not taller than needed. */
export function cost({ width, height, narrow }, room) {
  const scale = Math.max(SMALLEST_SCALE, Math.min(1, room / width));
  const hidden = Math.max(0, width * scale - room) / room;
  return (hidden ? 2 + hidden * 2 : 0) + (1 - scale) * 4 + (height * scale / room) * 0.6 + (narrow ? 0.1 : 0);
}

/** Arrows that run against the ones before them. They must not turn the diagram around. */
export function backward(arrows) {
  const next = new Map(), back = new Set();
  const reaches = (from, to, seen = new Set()) => from === to || (!seen.has(from) && (seen.add(from), (next.get(from) ?? []).some(n => reaches(n, to, seen))));
  for (const { id, from, to } of arrows) {
    if (from !== to && reaches(to, from)) back.add(id);
    else next.set(from, [...next.get(from) ?? [], to]);
  }
  return back;
}

/** Makes an `arrange` out of `place(graph, 'RIGHT' | 'DOWN', narrow)`, choosing as canvas does today. */
export const arrangeWith = place => async (graph, direction) => {
  const tries = [];
  for (const d of direction ? [direction.toUpperCase()] : ['RIGHT', 'DOWN']) for (const narrow of [false, true]) tries.push({ ...await place(graph, d, narrow), narrow, direction: d });
  return choose(tries);
};
export function choose(tries) {
  const chosen = new Map();
  for (const tier of TIERS) {
    const best = tries.reduce((a, b) => (cost(b, tier.width) < cost(a, tier.width) ? b : a));
    chosen.set(best, [...chosen.get(best) ?? [], tier.name]);
  }
  return [...chosen].map(([layout, tiers]) => ({ ...layout, tiers }));
}

/** Takes out steps of less than two pixels, which come from rounding and look like a mistake. */
export function straighten([first, ...others]) {
  const points = [first];
  for (const p of others) {
    const last = points.at(-1);
    points.push({ x: Math.abs(p.x - last.x) < 2 ? last.x : p.x, y: Math.abs(p.y - last.y) < 2 ? last.y : p.y });
  }
  return points;
}
