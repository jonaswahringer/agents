/* The command: what it writes, what it refuses, and which files it reads. */
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, readdirSync, readFileSync, symlinkSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterAll, beforeAll, describe, setDefaultTimeout, test } from 'bun:test';
import { canvas, local, workspace } from './helpers.mjs';

setDefaultTimeout(30000);
const LIMIT = 512000; // the largest page T3 Code shows in a thread
let space;
beforeAll(() => { space = workspace(); });
afterAll(() => space.remove());
const draw = (text, ...args) => canvas('draw', space.file('page.canvas', text), ...args);
const page = block => `root = Canvas("T", [x])\nx = ${block}`;

describe('draw', () => {
  for (const name of readdirSync(local('../examples'))) test(`${name} becomes one small page that loads nothing`, () => {
    const out = join(space.folder, `${name}.html`), result = canvas('draw', local(`../examples/${name}`), '-o', out);
    assert.equal(result.status, 0, result.err);
    const html = readFileSync(out, 'utf8');
    assert.ok(html.length < LIMIT, `${html.length}`);
    assert.ok(!/<(?:script|img|iframe)[^>]*\ssrc=|<link|@import|url\((?!data:)/.test(html), 'it loads something');
    const drawn = html.slice(html.indexOf('<main>'), html.indexOf('</main>'));
    assert.ok(!/undefined|NaN|\[object/.test(drawn), 'a value is missing');
    assert.ok(!/\d(?:[sld]?vh|[sld]?vb|[sld]?vmax)\b/.test(html.replace(/base64,[^)]*/g, '')), 'a height depends on the window'); // T3 Code refuses heights that depend on the window
  });
  test('writes next to the file unless told otherwise', () => {
    assert.equal(draw(page('Text("a")')).status, 0);
    assert.ok(existsSync(join(space.folder, 'page.html')));
  });
  test('the same text gives the same page', () => {
    const [a, b] = ['a.html', 'b.html'].map(name => { const out = join(space.folder, name); canvas('draw', local('../examples/architecture.canvas'), '-o', out); return readFileSync(out, 'utf8'); });
    assert.equal(a, b);
  });
  test('whatever is written stays text', () => {
    const bad = '</script><img src=x onerror=alert(1)>\\"\'';
    const result = draw(page(`Tabs([Tab("${bad}", [Text("${bad} [x](javascript:alert(1)) [y](https://a.b/\\"onclick=x)"), d]), Tab("b", [Table(["${bad}"], [["${bad}"]]), Bars([Bar("${bad}", 1)], {unit: "${bad}"})])])\nd = Diagram([a, c], [Arrow(a, c, "${bad}")], {title: "${bad}"})\na = Box("${bad}", "service", "${bad}", {type: "${bad}", text: "${bad}"})\nc = Choice("${bad}")`));
    assert.equal(result.status, 0, result.err);
    const html = readFileSync(join(space.folder, 'page.html'), 'utf8');
    assert.ok(html.split('&lt;/script&gt;&lt;img src=x').length > 10, 'the text is missing');
    assert.ok(!/<img|href="javascript|"onclick/.test(html), 'text became markup');
    assert.equal(html.match(/<\/script>/g).length, 1);
  });
});

test('a box says exactly what it is, in the colour of its group', () => {
  assert.equal(draw(page('Diagram([a, b, c], [])\na = Box("A", "agent")\nb = Box("B", "database")\nc = Box("C", "service", null, {type: "payments"})')).status, 0);
  const html = readFileSync(join(space.folder, 'page.html'), 'utf8');
  for (const [colour, word] of [['model', 'AGENT'], ['data', 'DATABASE'], ['code', 'PAYMENTS']]) assert.match(html, new RegExp(`class="node kind-${colour}"[^]{0,300}>${word}<`));
});
test('an arrow shows its action by tips, line and sign, and the key explains it', () => {
  const look = action => {
    assert.equal(draw(page(`Diagram([a, b], [Arrow(a, b, "x", "${action}")])\na = Box("A", "service")\nb = Box("B", "service")`)).status, 0);
    const html = readFileSync(join(space.folder, 'page.html'), 'utf8').split('<main>')[1], arrow = /<g class="arrow[^]*?<\/text>/.exec(html)[0];
    assert.ok(html.includes(`<b>${action}</b>`), 'no key');
    return [arrow.match(/<polygon/g).length, arrow.includes('dashed'), arrow.includes('class="sign"')];
  };
  assert.deepEqual(['asks', 'reads', 'writes', 'sends', 'starts', 'uses'].map(look), [[2, false, false], [2, true, false], [1, false, false], [1, true, false], [1, false, true], [1, false, true]]);
  canvas('draw', local('../examples/arrows.canvas'), '-o', join(space.folder, 'page.html'));
  assert.equal(readFileSync(join(space.folder, 'page.html'), 'utf8').match(/<ul class="key">[^]*?<\/ul>/)[0].match(/<li>/g).length, 6);
});
test('small numbers stay apart, and sums have no rounding errors', () => {
  assert.equal(draw(page('Grid([Table(["n"], [[0.00001], [0.00002], [1234567.89], [1234567890123457]]), Bars([Bar("b", [0.1, 0.2])], {parts: ["p", "q"]})])')).status, 0);
  const html = readFileSync(join(space.folder, 'page.html'), 'utf8');
  for (const shown of ['>0.00001<', '>0.00002<', '>1,234,567.89<', '>1,234,567,890,123,457<', '>0.3<']) assert.ok(html.includes(shown), shown);
});

describe('refuses', () => {
  test('a file with problems, and names them with their lines', () => {
    const { status, err } = draw('root = Canvas("T", [x])\nx = Txt("a")');
    assert.equal(status, 1);
    assert.match(err, /page\.canvas:2: .*Txt/);
  });
  test('to overwrite its own input', () => {
    const file = space.file('same.canvas', page('Text("a")'));
    assert.equal(canvas('draw', file, '-o', file).status, 1);
    assert.equal(readFileSync(file, 'utf8'), page('Text("a")'));
  });
  test('wrong use', () => {
    for (const args of [[], ['paint'], ['draw'], ['draw', 'a', 'b'], ['draw', 'a', '--wat']]) assert.equal(canvas(...args).status, 2, args.join(' '));
    assert.match(canvas('draw', 'missing.canvas').err, /no such file/);
    assert.equal(canvas('--help').status, 0);
  });
});

describe('sources', () => {
  let repo;
  const git = (...args) => execFileSync('git', ['-C', repo, '-c', 'user.name=t', '-c', 'user.email=t@example.com', ...args], { stdio: 'ignore' });
  const source = (path, folder = repo) => { const result = canvas('draw', space.file('s.canvas', page(`Source("${path}")`)), '--repo', folder); return { ...result, html: () => readFileSync(join(space.folder, 's.html'), 'utf8') }; };
  beforeAll(() => {
    repo = join(space.folder, 'repo');
    mkdirSync(join(repo, 'src'), { recursive: true });
    writeFileSync(join(repo, 'src/a.ts'), Array.from({ length: 80 }, (_, i) => `line <${i + 1}>`).join('\n') + '\n');
    writeFileSync(join(repo, '.env'), 'SECRET=1\n');
    writeFileSync(join(repo, '.gitignore'), '.env\n');
    writeFileSync(join(space.folder, 'outside.txt'), 'private\n');
    symlinkSync(join(space.folder, 'outside.txt'), join(repo, 'link.txt'));
    symlinkSync('src/a.ts', join(repo, 'inside.txt'));
    git('init'); git('add', '.'); git('commit', '-m', 'x');
  });
  test('copies the lines and the commit', () => {
    const { status, err, html } = source('src/a.ts:2-3');
    assert.equal(status, 0, err);
    assert.match(html(), /<i>2<\/i>line &lt;2&gt;\n<i>3<\/i>line &lt;3&gt;<\/pre>/);
    assert.match(html(), /a\.ts<span class="muted">:2-3 · [0-9a-f]{7,}<\/span>/);
  });
  test('says when the file is not as committed', () => {
    writeFileSync(join(repo, 'src/b.ts'), 'new\n');
    assert.match(source('src/b.ts').html(), /with uncommitted changes/);
  });
  test('stays inside the repository and away from ignored files', () => {
    for (const [path, reason] of [['.env', /ignored by Git/], ['../outside.txt', /is outside/], ['link.txt', /is outside/], ['.git/config', /is outside/], ['inside.txt', /is a link. Use src\/a\.ts/], ['none.ts', /is not in/], ['src/a.ts:70-90', /has 80 lines/], ['src/a.ts:1-80', /at most 60/], ['src/a.ts:9-3', /does not exist/]]) {
      const { status, err } = source(path);
      assert.equal(status, 1, path);
      assert.match(err, reason, path);
    }
  });
  test('a folder inside a repository opens only that folder', () => {
    assert.equal(source('a.ts:1-2', join(repo, 'src')).status, 0);
    assert.match(source('../.gitignore', join(repo, 'src')).err, /is outside/);
    writeFileSync(join(repo, 'src/.env'), 'SECRET=2\n');
    assert.match(source('.env', join(repo, 'src')).err, /ignored by Git/);
  });
  test('a checkout inside the repository has to be named itself', () => {
    const inner = join(repo, 'inner');
    mkdirSync(inner);
    execFileSync('git', ['-C', inner, 'init'], { stdio: 'ignore' });
    writeFileSync(join(inner, '.git/info/exclude'), 'key.txt\n');
    writeFileSync(join(inner, 'key.txt'), 'SECRET=3\n');
    assert.match(source('inner/key.txt').err, /is in another Git checkout/);
    assert.match(source('key.txt', inner).err, /ignored by Git/);
  });
  test('need a repository', () => {
    assert.match(canvas('check', space.file('s.canvas', page('Source("a.ts")')), '--repo', space.folder).err, /not in a Git repository/);
  });
});
