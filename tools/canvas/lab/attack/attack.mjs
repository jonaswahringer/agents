/* node attack.mjs <engine> <from> <to>    draws made-up awkward diagrams, closed and opened, one JSON line each into out/. Stops after 45 s and prints the number to go on from. */
import { appendFileSync } from 'node:fs'; import { performance } from 'node:perf_hooks';
import { all, closed } from '../graphs.mjs'; import { measureAll, movement } from '../metrics.mjs'; import { more } from './more.mjs'; import { made, openBox } from './gen.mjs';
import { createRequire } from 'node:module';
const [e, a, b, a0 = a] = process.argv.slice(2); let thrown = [];
{ const C = createRequire(new URL('../engines/elk.mjs', import.meta.url))(process.env.ELKJS ? 'elkjs/lib/elk.bundled.js' : '@openedges/elk-layout'), P = (C.default ?? C).prototype, was = P.layout; P.layout = function (...x) { return Promise.resolve().then(() => was.apply(this, x)).catch(error => { thrown.push(String(error?.message ?? error).slice(0, 160)); throw error; }); }; }
const { arrange } = await import(`../engines/${e}.mjs`), file = new URL(`../out/attack-${e}${process.env.ELKJS ? 'js' : ''}-${a0}.jsonl`, import.meta.url), t0 = Date.now();
const out = [];
async function draw(tag, g, before, was) {
  const t = performance.now(); let ls; thrown = [];
  try {
    ls = await arrange(g, g.direction, before);
    const ms = performance.now() - t, m = measureAll(g, ls), mv = before && movement(before.layouts, ls, before.opened, before.graph), wasM = before && measureAll(before.graph, before.layouts);
    out.push({ ...tag, ms, thrown: [...new Set(thrown)], tiers: m.map((x, i) => { const l = ls.find(l => l.tiers.includes(x.tier)), q = x.broken ? null : more(g, l); return { tier: x.tier, dir: l.direction, w: l.width, h: l.height, broken: x.broken, faults: Object.fromEntries(Object.entries(x.faults).filter(([, v]) => v)), say: x.say.filter(s => !s.startsWith('lineOnTitle')).slice(0, 6), x: x.crossings, b: x.bends, arrows: x.arrows, detour: x.detour, against: x.against, forward: x.forward, dis: x.disordered, rows: x.rows, scrolls: x.scrolls, scale: x.scale, cost: x.cost, more: q && Object.fromEntries(Object.entries(q.n).filter(([, v]) => v)), moreSay: q?.say.slice(0, 5), ...(mv ? { extra: mv[i].extra, mean: mv[i].mean, max: mv[i].max, swapped: mv[i].swapped, pairs: mv[i].pairs, fitBefore: !wasM[i].scrolls, scaleBefore: wasM[i].scale, flipped: before.layouts.find(l => l.tiers.includes(x.tier)).direction !== l.direction } : {}) }; }) });
    return ls;
  } catch (error) { out.push({ ...tag, thrown: [...new Set(thrown)], error: String(error?.stack ?? error).slice(0, 300) }); return null; }
}
let s = +a;
for (; s <= +b; s++) {
  const { graph: g, features, n } = made(s), tag = k => ({ seed: s, n, features, kind: k }), frames = all(g.items).filter(i => i.items), boxes = all(g.items).filter(i => i.node.typeName === 'Box');
  const top = await draw(tag('plain'), g);
  for (const f of frames) { const c = closed(g, f.id), l = await draw({ ...tag('closed'), id: f.id }, c); if (l) await draw({ ...tag('openFrame'), id: f.id }, g, { layouts: l, opened: f.id, graph: c }); }
  // second after the first, where neither holds the other
  const pairs = frames.flatMap((f, i) => frames.slice(i + 1).map(h => [f.id, h.id])).filter(([p, q]) => ![p, q].some((z, i) => all(frames.find(f => f.id === z).items).some(k => k.id === [q, p][i])));
  for (const [p, q] of pairs.slice(0, 2)) { const one = closed(g, q), none = closed(one, p), l0 = await draw({ ...tag('closed2'), id: p }, none); const l1 = l0 && await draw({ ...tag('openFirst'), id: p }, one, { layouts: l0, opened: p, graph: none }); if (l1) await draw({ ...tag('openSecond'), id: `${p} then ${q}` }, g, { layouts: l1, opened: q, graph: one }); }
  for (const f of frames) for (const h of all(f.items).filter(i => i.items)) { const mid = closed(g, h.id), none = closed(mid, f.id), l0 = await draw({ ...tag('closed2'), id: f.id }, none), l1 = l0 && await draw({ ...tag('openFirst'), id: f.id }, mid, { layouts: l0, opened: f.id, graph: none }); if (l1) await draw({ ...tag('openInside'), id: `${f.id} then ${h.id}` }, g, { layouts: l1, opened: h.id, graph: mid }); }
  // every box for every 4th diagram, two boxes for the others
  const some = s % 4 === 0 ? boxes : [boxes[s % boxes.length], boxes[(s * 7 + 3) % boxes.length]].filter((x, i, l) => x && l.indexOf(x) === i); let first;
  if (top) for (const [i, x] of some.entries()) { const o = openBox(g, x.id, i % 2), l = await draw({ ...tag('openBox'), id: x.id, inner: i % 2 }, o, { layouts: top, opened: x.id, graph: g }); if (!i && l) first = { id: x.id, o, l }; }
  if (first) { const other = boxes.find(x => x.id !== first.id); if (other) await draw({ ...tag('openSecond'), id: `${first.id} then ${other.id}` }, openBox(first.o, other.id, 0, 'q'), { layouts: first.l, opened: other.id, graph: first.o });
    await draw({ ...tag('openInside'), id: `${first.id} then px2` }, openBox(first.o, 'px2', 0, 'q'), { layouts: first.l, opened: 'px2', graph: first.o }); }
  if (Date.now() - t0 > 45000) { s++; break; }
}
appendFileSync(file, out.map(o => JSON.stringify(o)).join('\n') + '\n');
console.log(s);
