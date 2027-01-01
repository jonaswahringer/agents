/* node time-open.mjs <engine>    milliseconds to open a box, median of 7, in a warm process. ELKJS=1 uses elkjs. */
import { pairs } from './graphs.mjs';
const { arrange } = await import(`./engines/${process.argv[2]}.mjs`), out = {};
for (const p of pairs.filter(p => !p.name.includes('25'))) {
  const before = await arrange(p.closed, p.closed.direction), t = [];
  for (let i = 0; i < 7; i++) { const a = performance.now(); await arrange(p.open, p.open.direction, { layouts: before, opened: p.id, graph: p.closed }); t.push(performance.now() - a); }
  out[p.name] = Math.round(t.sort((a, b) => a - b)[3]);
}
console.log(process.argv[2], process.env.ELKJS ? 'elkjs' : '', JSON.stringify(out));
