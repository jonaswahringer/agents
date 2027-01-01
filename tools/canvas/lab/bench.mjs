/* node bench.mjs <engine> [graph ...]      faults, costs and movement of one engine, as a table; details with names
   node bench.mjs <engine> --json           the same as JSON for compare.mjs */
import { mkdirSync, writeFileSync } from 'node:fs';
import { everything, big, pairs } from './graphs.mjs';
import { measureAll, movement } from './metrics.mjs';

/** Everything that is measured without a clock. */
export async function bench(engine, { names = [], withBig = true } = {}) {
  const { arrange } = await import(`./engines/${engine}.mjs`);
  const wanted = n => !names.length || names.includes(n), rows = [], moves = [];
  const print = l => JSON.stringify(l.map(({ places, routes, ...x }) => ({ ...x, places: [...places], routes: [...routes] })));
  for (const graph of [...everything, ...(withBig ? big() : [])].filter(g => wanted(g.name))) {
    try {
      const once = await arrange(graph, graph.direction), twice = await arrange(graph, graph.direction);
      rows.push({ graph: graph.name, same: print(once) === print(twice), tiers: measureAll(graph, once) });
    } catch (error) { rows.push({ graph: graph.name, error: String(error?.stack ?? error).slice(0, 400) }); }
  }
  for (const pair of pairs.filter(p => wanted(p.name))) {
    try {
      const before = await arrange(pair.closed, pair.closed.direction), after = await arrange(pair.open, pair.open.direction, { layouts: before, opened: pair.id, graph: pair.closed });
      moves.push({ pair: pair.name, tiers: movement(before, after, pair.id, pair.closed), open: measureAll(pair.open, after) });
    } catch (error) { moves.push({ pair: pair.name, error: String(error?.stack ?? error).slice(0, 400) }); }
  }
  return { engine, rows, moves };
}

const sum = (list, f) => list.reduce((n, x) => n + f(x), 0);
/** An arrow under a frame title is a blemish, not a fault: canvas draws the title on top with a border of background around it. */
const faultsOf = t => sum(Object.entries(t.faults), ([k, n]) => (k === 'lineOnTitle' ? 0 : n));
export function summary({ engine, rows, moves }) {
  const tiers = rows.flatMap(r => r.tiers ?? []).filter(t => !t.broken), m = moves.flatMap(x => x.tiers ?? []), open = moves.flatMap(x => x.open ?? []);
  const faults = {};
  for (const t of tiers) for (const [k, v] of Object.entries(t.faults)) if (v) faults[k] = (faults[k] ?? 0) + v;
  const openFaults = {};
  for (const t of open) for (const [k, v] of Object.entries(t.faults)) if (v) openFaults[k] = (openFaults[k] ?? 0) + v;
  return {
    engine, errors: rows.filter(r => r.error).length + moves.filter(r => r.error).length, broken: rows.flatMap(r => r.tiers ?? []).filter(t => t.broken).length, unstable: rows.filter(r => r.same === false).length,
    cleanDrawings: `${tiers.filter(t => !faultsOf(t)).length}/${tiers.length}`, faults, crossings: sum(tiers, t => t.crossings), bendsPerArrow: +(sum(tiers, t => t.bends) / sum(tiers, t => t.arrows)).toFixed(2),
    detour: +(sum(tiers, t => t.detour) / tiers.length).toFixed(2), againstDirection: `${sum(tiers, t => t.against)}/${sum(tiers, t => t.forward)}`,
    notAsWritten: `${sum(tiers, t => t.disordered)}/${sum(tiers, t => t.rows)}`, scrolls: tiers.filter(t => t.scrolls).length, meanCost: +(sum(tiers, t => t.cost) / tiers.length).toFixed(3),
    openExtra: +(sum(m, t => t.extra) / m.length).toFixed(0), openMean: +(sum(m, t => t.mean) / m.length).toFixed(0), openWorst: Math.round(Math.max(0, ...m.map(t => t.max))), openSwapped: +(100 * sum(m, t => t.swapped) / sum(m, t => t.pairs)).toFixed(1), openFaults, openCost: +(sum(open, t => t.cost) / open.length).toFixed(3),
  };
}

if (import.meta.main ?? process.argv[1].endsWith('bench.mjs')) {
  const [engine, ...rest] = process.argv.slice(2), names = rest.filter(r => !r.startsWith('--'));
  const result = await bench(engine, { names, withBig: !rest.includes('--no-big') });
  if (rest.includes('--json')) { mkdirSync(new URL('out/', import.meta.url), { recursive: true }); writeFileSync(new URL(`out/${engine}.json`, import.meta.url), JSON.stringify(result)); }
  else {
    for (const r of result.rows) console.log(r.graph.padEnd(20), r.error ?? r.tiers.map(t => (t.broken ? 'BROKEN' : `${t.tier}${t.direction?.[0] ?? '?'} ${t.width}x${t.height} x${t.crossings} b${t.bends} d${t.detour.toFixed(1)}${t.against ? ` against${t.against}` : ''}${t.scrolls ? ' scrolls' : ''} f${faultsOf(t)}`)).join(' | '), r.same === false ? 'NOT THE SAME TWICE' : '');
    for (const r of result.moves) console.log(`open ${r.pair}`.padEnd(24), r.error ?? r.tiers.map((t, i) => `${t.tier} extra ${t.extra.toFixed(0)} mean ${t.mean.toFixed(0)} max ${t.max.toFixed(0)} swapped ${t.swapped}/${t.pairs} f${faultsOf(r.open[i])}`).join(' | '));
    if (names.length) for (const r of [...result.rows, ...result.moves]) for (const t of r.tiers ?? []) { const say = t.say ?? r.open.find(o => o.tier === t.tier).say; if (say.length) console.log(`  ${r.graph ?? r.pair} ${t.tier}: ${say.join('; ')}`); }
  }
  console.log(JSON.stringify(summary(result), null, 1));
}
