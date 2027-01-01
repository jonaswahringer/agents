/* node again.mjs : all small inputs once more with this engine */
import { readdirSync, readFileSync } from 'node:fs'; import { look } from './shrink.mjs';
for (const f of readdirSync(new URL('small/', import.meta.url)).filter(f => /json$/.test(f)).sort()) { const r = await look(JSON.parse(readFileSync(new URL('small/' + f, import.meta.url)))).catch(e => [{ t: 'ERR ' + e.message }]); console.log(f.padEnd(16), [...new Set(r.map(x => `${x.tier} ${x.t}`))].join(' | ').slice(0, 300) || 'clean'); }
