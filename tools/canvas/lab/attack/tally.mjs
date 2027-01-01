/* node tally.mjs <jsonl> ... : faults, unrest and clutter of attack results */
import { readFileSync } from 'node:fs';
const [label, ...files] = process.argv.slice(2), d = files.flatMap(f => readFileSync(f, 'utf8').trim().split('\n').map(JSON.parse));
const t = d.flatMap(r => (r.tiers ?? []).map(x => ({ r, ...x }))), bad = x => Object.entries(x.faults).filter(([k]) => k !== 'lineOnTitle'), m = (l, f) => l.reduce((n, x) => n + f(x), 0) / l.length, o = t.filter(x => x.extra !== undefined);
const kinds = {}; for (const x of t) for (const [k, v] of bad(x)) kinds[k] = (kinds[k] ?? 0) + 1;
console.log(label, JSON.stringify({ drawings: d.length, nothing: d.filter(r => r.error).length, faulty: d.filter(r => r.tiers?.some(x => bad(x).length || x.broken)).length, kinds, extra: +m(o, x => x.extra).toFixed(1), over60: +(100 * m(o, x => +(x.extra >= 60))).toFixed(1), swapped: +(100 * m(o, x => +(x.swapped > 0))).toFixed(1), crossings: +m(t, x => x.x).toFixed(2), bends: +(t.reduce((n, x) => n + x.b, 0) / t.reduce((n, x) => n + x.arrows, 0)).toFixed(2), fellBack: d.filter(r => r.thrown?.length).length }));
