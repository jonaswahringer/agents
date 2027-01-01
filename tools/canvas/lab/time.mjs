/* node time.mjs <engine> [runs]     how long an engine takes, each run in a fresh process, as in a real `canvas draw`.
   alone     loading the engine and arranging one diagram for three widths
   warm      the same diagram once more in the same process
   whole     a full `canvas draw`, with the engine put in place of src/layout.mjs while loading
   The third argument picks sizes: node time.mjs dagre 3 made-25,star-50. Run nothing else meanwhile. */
import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { loadavg, tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { star, system } from './generate.mjs';

const [engine, runs = 5, only] = process.argv.slice(2), here = p => fileURLToPath(new URL(p, import.meta.url));
const middle = list => [...list].sort((a, b) => a - b)[list.length >> 1];
if (engine === '--one') {
  const [, , , name, kind, n] = process.argv;
  const { graphOf } = await import('./graphs.mjs'), graph = graphOf('t', (kind === 'star' ? star : system)(+n), 'd');
  const a = performance.now(), { arrange } = await import(`./engines/${name}.mjs`);
  await arrange(graph); const b = performance.now(); if (b - a < 3000) await arrange(graph); // a slow one is as slow the second time
  const c = performance.now(); console.log(JSON.stringify([b - a, b - a < 3000 ? c - b : b - a]));
  process.exit();
}
const folder = mkdtempSync(join(tmpdir(), 'canvas time '));
const result = { engine, load: loadavg()[0].toFixed(1), sizes: {} };
for (const [kind, n] of [['made', 6], ['made', 12], ['made', 25], ['made', 50], ['made', 100], ['star', 50], ['star', 100]].filter(([k, n]) => !only || only.split(',').includes(`${k}-${n}`))) {
  const text = join(folder, `${kind}-${n}.canvas`), alone = [], warm = [], whole = [];
  writeFileSync(text, (kind === 'star' ? star : system)(n));
  for (let i = 0; i < +runs; i++) {
    const one = spawnSync(process.execPath, [here('time.mjs'), '--one', engine, kind, n], { encoding: 'utf8' });
    if (one.status) { console.error(one.stderr); break; }
    const [a, w] = JSON.parse(one.stdout); alone.push(a); warm.push(w);
    const start = performance.now();
    const all = spawnSync(process.execPath, ['--import', here('swap.mjs'), here('../canvas.mjs'), 'draw', text], { encoding: 'utf8', env: { ...process.env, ENGINE: engine } });
    whole.push(performance.now() - start);
    if (all.status) { console.error(all.stderr); break; }
    if (a > 8000) break; // slow ones once is enough to see
  }
  result.sizes[`${kind}-${n}`] = { runs: alone.length, alone: Math.round(middle(alone)), warm: Math.round(middle(warm)), whole: Math.round(middle(whole)) };
}
rmSync(folder, { recursive: true });
console.log(JSON.stringify(result));
