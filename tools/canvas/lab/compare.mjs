/* node compare.mjs <engine> ...    one table of everything without a clock. Diagrams up to 15 boxes count, as canvas is meant for those.
   --big also draws 50 and 100 boxes, which takes the slow engines a minute. Start one process per engine to compare faster. */
import { bench, summary } from './bench.mjs';
const small = r => !/made-(25|50|100)|star/.test(r.graph ?? r.pair), table = {};
const withBig = process.argv.includes('--big');
for (const engine of process.argv.slice(2).filter(a => a !== '--big')) {
  const all = await bench(engine, { withBig }), s = summary({ engine, rows: all.rows.filter(small), moves: all.moves.filter(small) }), big = summary({ engine, rows: all.rows.filter(r => !small(r)), moves: all.moves.filter(r => !small(r)) });
  const serious = f => Object.entries(f).filter(([k]) => k !== 'lineOnTitle').reduce((n, [, v]) => n + v, 0);
  table[engine] = { clean: s.cleanDrawings, faultsOpen: serious(s.openFaults), crossings: s.crossings, 'bends/arrow': s.bendsPerArrow, detour: s.detour, against: s.againstDirection, notAsWritten: s.notAsWritten, onTitle: s.faults.lineOnTitle, scrolls: s.scrolls, cost: s.meanCost, openExtra: s.openExtra, openSwapped: s.openSwapped, openCost: s.openCost, bigClean: big.cleanDrawings, bigCrossings: big.crossings };
}
console.table(table);
