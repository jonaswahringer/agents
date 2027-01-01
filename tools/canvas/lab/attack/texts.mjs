import { readdirSync, readFileSync, writeFileSync } from 'node:fs'; import { write } from './shrink.mjs';
for (const f of readdirSync(new URL('small/', import.meta.url)).filter(f => /json$/.test(f))) { const m = JSON.parse(readFileSync(new URL('small/' + f, import.meta.url))); writeFileSync(new URL('small/' + f.replace('json', 'canvas'), import.meta.url), write(m)); }
