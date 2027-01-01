/* How the code is put together: every folder has one job, and uses only those below it. */
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { test } from 'bun:test';
import { MARKERS } from '../page/markers.mjs';
import { local } from './helpers.mjs';

const ORDER = ['model', 'layout', 'drawing', 'kit', 'language', 'page'];
const filesIn = folder => readdirSync(local(`../${folder}`)).filter(f => f.endsWith('.mjs')).map(name => ({ name: `${folder}/${name}`, text: readFileSync(local(`../${folder}/${name}`), 'utf8') }));
const importsOf = text => [...text.replace(/\/\*[^]*?\*\/|(?<=^|\s)\/\/.*$/gm, ' ').matchAll(/\b(?:from|import)\b\s*\(?\s*(['"`])(\.[^'"`]+)\1/g)].map(m => m[2]);

test('a folder uses only itself and the folders below it', () => {
  const wrong = ORDER.flatMap((folder, at) => filesIn(folder).flatMap(({ name, text }) => importsOf(text)
    .filter(path => path.startsWith('../') && ![...ORDER.slice(0, at), 'vendor'].includes(path.split('/')[1])).map(path => `${name} uses ${path}`)));
  assert.deepEqual(wrong, []);
});
test('ELK is known to one file, and OpenUI only to the components and the language', () => {
  const users = word => ORDER.flatMap(filesIn).filter(({ text }) => new RegExp(`import \\{[^}]*\\b${word}\\b[^}]*\\} from '../vendor`).test(text)).map(f => f.name);
  assert.deepEqual(users('ELK'), ['layout/diagram.mjs']);
  assert.deepEqual([...users('defineComponent'), ...users('createParser')], ['kit/define.mjs', 'language/read.mjs']);
});
test('every marker is written, read and explained', () => {
  const written = [...filesIn('drawing'), ...filesIn('kit')].flatMap(({ text }) => text.match(/\bdata-[a-z]+(?:-[a-z]+)*/g) ?? []);
  const script = readFileSync(local('../page/canvas.js'), 'utf8');
  const read = [...script.match(/\bdata-[a-z]+(?:-[a-z]+)*/g), ...[...script.matchAll(/dataset\.([a-zA-Z]+)/g)].map(m => `data-${m[1].replace(/[A-Z]/g, c => `-${c.toLowerCase()}`)}`)];
  const names = list => [...new Set(list)].sort();
  assert.deepEqual(names(written), names(Object.keys(MARKERS)), 'written');
  assert.deepEqual(names(read), names(Object.keys(MARKERS)), 'read');
});
