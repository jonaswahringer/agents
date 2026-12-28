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
  const bad = page('bad.html', '<p>No body end</p>\n'), cut = page('cut.html', '<body>\n<!-- redline: x -->\n</body>\n'), good = page('good.html', '<body><p>Hi</p></body>');
  const { status, stderr } = run('add', bad, cut, join(folder, 'none.html'), good);
  expect(status).toBe(1);
  expect(stderr).toMatch(/bad\.html: it has no <\/body>[^]*cut\.html: .*no end mark[^]*none\.html: no such file/);
  expect(readFileSync(bad, 'utf8')).toBe('<p>No body end</p>\n');
  expect(readFileSync(cut, 'utf8')).toBe('<body>\n<!-- redline: x -->\n</body>\n');
  expect(readFileSync(good, 'utf8')).toContain('<!-- redline: ');
});

test('unknown commands and options explain themselves', () => {
  for (const args of [[], ['open', 'x.html'], ['add'], ['chat'], ['chat', 'x.html', '--wrong'], ['chat', 'x.html', '--port', 'x']]) {
    const { status, stderr } = run(...args);
    expect(status, args.join(' ')).toBe(2);
    expect(stderr).toContain('usage: redline add');
  }
  expect(run('--help').stdout).toContain('usage: redline add');
});
