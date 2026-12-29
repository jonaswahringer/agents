/* redline add, and the command itself. */
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterAll, beforeAll, expect, test } from 'bun:test';
import { local } from './helpers.mjs';

let folder;
beforeAll(() => { folder = mkdtempSync(join(tmpdir(), 'redline add ')); symlinkSync(local('../redline'), join(folder, 'redline')); });
afterAll(() => rmSync(folder, { recursive: true, force: true }));
const run = (...args) => spawnSync(join(folder, 'redline'), args, { encoding: 'utf8' }); // through a link, as installed
const page = (name, html) => { const file = join(folder, name); writeFileSync(file, html); return file; };

test('add puts editing before the last </body>, once', () => {
  const file = page('a page.html', '<!doctype html>\n<title>T</title><body>\n<p>One \\n $& &amp; two</p>\n<pre>&lt;/body></pre></body></html>\n');
  expect(run('add', file).status).toBe(0);
  const once = readFileSync(file, 'utf8');
  expect(once.match(/^<!-- redline: /gm)).toHaveLength(1);
  expect(once).toContain('<p>One \\n $& &amp; two</p>\n<pre>&lt;/body></pre>\n<!-- redline: ');
  expect(once.endsWith('<!-- /redline -->\n</body></html>\n')).toBe(true);
  expect(run('add', file).status).toBe(0);
  expect(readFileSync(file, 'utf8')).toBe(once);
  writeFileSync(file, once.replace("'use strict';", "'an older copy';"));
  run('add', file);
  expect(readFileSync(file, 'utf8')).toBe(once);
});

test('a page it can’t handle stays as it is, and the others still get done', () => {
  const CUT = '<body>\n<!-- redline: x -->\n<style data-redline>\n</style>\n<p>Mine</p>\n</body>\n';
  const FRAME = `<body><p>x</p><iframe srcdoc="<body>y</body>"></iframe>`;
  const frame = page('frame.html', FRAME), bad = page('bad.html', '<p>No body end</p>\n'), cut = page('cut.html', CUT), good = page('good.html', '<body><p>Hi</p></body>');
  const { status, stderr } = run('add', frame, bad, cut, join(folder, 'none.html'), good);
  expect(status).toBe(1);
  expect(stderr).toMatch(/bad\.html: it has no <\/body>[^]*cut\.html: .*changed by hand[^]*none\.html: no such file/);
  expect(readFileSync(bad, 'utf8')).toBe('<p>No body end</p>\n');
  expect(readFileSync(cut, 'utf8')).toBe(CUT);
  expect(readFileSync(frame, 'utf8')).toBe(FRAME);
  expect(readFileSync(good, 'utf8')).toContain('<!-- redline: ');
});

test('the end of the body is found wherever the page says </body>, and nothing else is touched', () => {
  const start = '<!doctype html>\n<body>\n<p>İstanbul ẞ</p>\n';
  const mine = '<!-- redline: my own note -->\n<p>Keep this</p>\n<!-- /redline -->\n';
  for (const [inner, end] of [['', '</BODY></html>'], [mine, '</body>\n'], ['<script>x = "</body>"</script>\n', '</body ><!-- the </body> is above -->'], ['', '</body>\n<p title=it\'s data-x="</body>">after</p>']]) {
    const file = page('ends.html', start + inner + end);
    for (let i = 0; i < 2; i++) {
      expect(run('add', file).status).toBe(0);
      const [before, after] = readFileSync(file, 'utf8').split(/<!-- redline: whoever[^]*<!-- \/redline -->\n/);
      expect([before, after]).toEqual([start + inner, end]);
    }
  }
});

test('a page in any encoding keeps every byte, and the added code reads the same in it', () => {
  const head = '<meta charset="windows-1252"><body>\r\n<p>caf', tail = '</p>\r\n</body>';
  const file = join(folder, 'old.html');
  writeFileSync(file, Buffer.from(`${head}\xe9 \x93x\x94${tail}`, 'latin1'));
  for (let i = 0; i < 2; i++) expect(run('add', file).status).toBe(0);
  const added = readFileSync(file, 'latin1');
  expect(added.startsWith(`${head}\xe9 \x93x\x94</p>\r\n<!-- redline: `)).toBe(true);
  expect(added.slice(added.indexOf('<!-- redline: '))).toMatch(/^[\0-\x7f]*$/);
  // An editor may change the line ends of the whole file.
  writeFileSync(file, added.replace(/\r?\n/g, '\r\n'), 'latin1');
  expect(run('add', file).status).toBe(0);
  expect(readFileSync(file, 'latin1')).toBe(added);
});

test('unknown commands and options explain themselves', () => {
  for (const args of [[], ['open', 'x.html'], ['add'], ['chat'], ['chat', 'x.html', '--wrong'], ['chat', 'x.html', '--port', 'x']]) {
    const { status, stderr } = run(...args);
    expect(status, args.join(' ')).toBe(2);
    expect(stderr).toContain('usage: redline add');
  }
  expect(run('--help').stdout).toContain('usage: redline add');
});
