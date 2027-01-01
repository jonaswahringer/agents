/* The command: what it writes, what it refuses, and how it links to code. */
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
    const drawn = html.slice(html.indexOf('<main>'), html.indexOf('</main>'));
    assert.ok(!/<img|href="javascript|"onclick/.test(drawn), 'text became markup');
    assert.ok(!/<img/.test(html), 'the text a page carries became markup');
    assert.equal(html.match(/<\/script>/g).length, 2, 'the text and the behaviour');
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
test('a page can start with a box open', () => {
  const file = local('../examples/architecture.canvas'), out = join(space.folder, 'page.html');
  const shown = () => readFileSync(out, 'utf8').match(/<section class="view"[^>]*>/g).map(tag => !tag.includes('hidden'));
  canvas('draw', file, '-o', out);
  assert.deepEqual(shown(), [true, false]);
  assert.equal(canvas('draw', file, '-o', out, '--open', 'redline chat').status, 0);
  assert.deepEqual(shown(), [false, true]);
  const { status, err } = canvas('draw', file, '-o', out, '--open', 'claude');
  assert.equal(status, 1);
  assert.match(err, /No box "claude" can be opened\. These can: redline chat/);
});
test('odd diagrams are drawn too', () => {
  const shop = 'a = Box("A", "service")\nb = Box("B", "service")\n', drawn = text => {
    const { status, err } = draw(page(text));
    assert.equal(status, 0, err);
    return readFileSync(join(space.folder, 'page.html'), 'utf8').split('<main>')[1].split('</main>')[0];
  };
  assert.equal(drawn(`Sequence([a, b], [Message(a, b, ""), Message(b, b, ""), Message(b, a, "x")])\n${shop}`).split('<svg')[1].match(/class="arrow/g).length, 3, 'messages without words');
  const opened = text => drawn(`Diagram([a, b, c], [Arrow(a, c, "x", "asks"), Arrow(c, c, "y", "uses")])\nc = Box("", "api", null, {inside: d})\nd = ${text}\n${shop}`).match(/class="frame opened/g).length;
  assert.ok(opened('Diagram([e], [])\ne = Box("E", "job")'), 'a box without a title');
  assert.ok(opened('Diagram([a, e, g, b], [Arrow(a, e, "in", "asks"), Arrow(a, g, "in too", "asks"), Arrow(g, b, "out", "sends")])\ne = Box("E", "job")\ng = Box("G", "job")'), 'more arrows inside than outside');
  assert.ok(opened('Diagram([a], [])'), 'nothing inside but what is around it');
  assert.ok(opened('Diagram([f, b], [Arrow(f, b, null, "uses")])\nf = Frame("F", [a])'), 'a frame with nothing else inside');
  assert.ok(opened('Diagram([f, a], [Arrow(a, g, null, "uses")], {direction: "right"})\nf = Frame("F", [g])\ng = Frame("G", [e])\ne = Box("E", "job")'), 'frames in frames');
  const [, first, second] = drawn(`Diagram([a, b], [go, go], {traces: [Trace("t", [go])]})\ngo = Arrow(a, b, "x", "asks")\n${shop}`).split('<svg')[1].split('<g class="arrow').map(text => /data-id="(\w+)"/.exec(text)?.[1]);
  assert.notEqual(first, second);
  assert.ok(readFileSync(join(space.folder, 'page.html'), 'utf8').includes(`data-step="${first}"`), 'a path uses the first of two');
});
test('a unit that is a word stands apart from its number', () => {
  const shown = unit => { draw(page(`Bars([Bar("b", 3)], {unit: "${unit}"})`)); return /class="bar-value">([^<]*)</.exec(readFileSync(join(space.folder, 'page.html'), 'utf8'))[1]; };
  assert.deepEqual(['lines', 'e\u0301tapes', 'MB', 's', '%', '$'].map(shown), ['3\u00a0lines', '3\u00a0e\u0301tapes', '3\u00a0MB', '3s', '3%', '$3']);
});
test('small numbers stay apart, and sums have no rounding errors', () => {
  assert.equal(draw(page('Grid([Table(["n"], [[0.00001], [0.00002], [1234567.89], [1234567890123457]]), Bars([Bar("b", [0.1, 0.2])], {parts: ["p", "q"]})])')).status, 0);
  const html = readFileSync(join(space.folder, 'page.html'), 'utf8');
  for (const shown of ['>0.00001<', '>0.00002<', '>1,234,567.89<', '>1,234,567,890,123,457<', '>0.3<']) assert.ok(html.includes(shown), shown);
});

describe('a page carries its text', () => {
  const back = file => canvas('text', file);
  const drawn = text => { const { status, err } = draw(text); assert.equal(status, 0, err); return back(join(space.folder, 'page.html')); };
  test('exactly as it was written', () => {
    const text = `\n${page(String.raw`Text("a\nb </script><!-- \"quotes\" \\u003c $& # // ü 🎨 <script id=\"canvas-text\">\\")`)}\r\n\n`;
    const result = drawn(text);
    assert.equal(result.status, 0, result.err);
    assert.equal(result.out, text);
  });
  test('without the comments', () => {
    const text = '# secret 1\nroot = Canvas("T", [ # secret "2\n  // secret 3\n  x // secret 4\n])\n\n  # secret 5\nx = Text("https://a.b/#c\n# not a comment")\n# secret 6';
    assert.equal(drawn(text).out, '\nroot = Canvas("T", [\n\n  x\n])\n\n\nx = Text("https://a.b/#c\n# not a comment")\n');
    assert.ok(!readFileSync(join(space.folder, 'page.html'), 'utf8').includes('secret'));
    assert.equal(drawn('```canvas 12" wide\nroot = Canvas("T", [x]) # secret\nx = Text("a\n```\nb")\n```').out, '\nroot = Canvas("T", [x])\nx = Text("a\n```\nb")\n');
    assert.equal(drawn('root = Canvas("T", [x])\r# secret\rx = Text("a")').out, 'root = Canvas("T", [x])\r\rx = Text("a")');
  });
  test('so it can be drawn again without the file', () => {
    const [first, second] = ['first', 'second'].map(name => join(space.folder, `${name}.html`));
    canvas('draw', local('../examples/plan.canvas'), '-o', first);
    // T3 Code adds its own parts to the pages it keeps.
    const kept = space.file('kept.html', readFileSync(first, 'utf8').replace('<head>', '<head><style id="t3-theme"></style><script>1</script>'));
    assert.equal(canvas('draw', space.file('again.canvas', back(kept).out), '-o', second).status, 0);
    assert.equal(readFileSync(second, 'utf8'), readFileSync(first, 'utf8'));
  });
  test('also when another tool wrote the tags its own way', () => {
    const text = page('Text("a")');
    draw(text);
    const html = readFileSync(join(space.folder, 'page.html'), 'utf8').replace('type="application/json" id="canvas-text"', "ID = 'canvas-text' type='application/json'").replace('</script>', '</SCRIPT ><script id="canvas-text-backup">"wrong"</script><script data-id="canvas-text">"wrong"</script>');
    assert.equal(back(space.file('tidy.html', html)).out, text);
  });
  test('and other files are refused', () => {
    for (const inside of ['<script>1</script>', ...['</script>', '{}</script>', '"a'].map(rest => `<script type="application/json" id="canvas-text">${rest}`)]) {
      const { status, out, err } = back(space.file('other.html', inside));
      assert.deepEqual([status, out], [1, ''], inside);
      assert.match(err, /^[^\n]*other\.html has no canvas text[^\n]*\n$/, inside);
    }
    const old = space.file('old.canvas', Buffer.from(page('Text("caf\xe9")'), 'latin1'));
    assert.match(canvas('draw', old).err, /old\.canvas is not UTF-8/);
    assert.match(back('missing.html').err, /no such file/);
  });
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
    for (const args of [[], ['paint'], ['draw'], ['text'], ['draw', 'a', 'b'], ['draw', 'a', '--wat']]) assert.equal(canvas(...args).status, 2, args.join(' '));
    assert.match(canvas('draw', 'missing.canvas').err, /no such file/);
    assert.equal(canvas('--help').status, 0);
  });
});

describe('sources', () => {
  let repo;
  const git = (...args) => execFileSync('git', ['-C', repo, '-c', 'user.name=t', '-c', 'user.email=t@example.com', ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim();
  const boxes = places => page(`Diagram([${places.map((_, i) => `b${i}`)}], [])\n${places.map((p, i) => `b${i} = Box("B", "service", null, {source: "${p}"})`).join('\n')}`);
  const source = (place, folder = repo) => { const result = canvas('draw', space.file('s.canvas', boxes([place])), '--repo', folder); return { ...result, shown: () => /<ul class="places"[^]*?<\/ul>/.exec(readFileSync(join(space.folder, 's.html'), 'utf8'))[0] }; };
  const pushed = () => git('update-ref', 'refs/remotes/origin/main', 'HEAD');
  beforeAll(() => {
    repo = join(space.folder, 'repo');
    mkdirSync(join(repo, 'src'), { recursive: true });
    for (const name of ['a.ts', 'my notes.md']) writeFileSync(join(repo, 'src', name), 'SECRET\n'.repeat(80));
    writeFileSync(join(repo, '.gitignore'), '.env\n');
    writeFileSync(join(repo, '.env'), 'SECRET=1\n');
    git('init'); git('add', '.'); git('commit', '-m', 'x');
    git('remote', 'add', 'origin', 'https://user:token@github.com/some-one/a.repo.git');
    pushed();
  });
  test('become links to the lines on GitHub, without the code or the login', () => {
    const { status, err, shown } = source('src/a.ts:2-3'), commit = git('rev-parse', 'HEAD');
    assert.equal(status, 0, err);
    assert.ok(shown().includes(`<a href="https://github.com/some-one/a.repo/blob/${commit}/src/a.ts?plain=1#L2-L3" target="_blank" rel="noopener">src/a.ts:2-3</a>`), shown());
    assert.ok(!/SECRET|token/.test(readFileSync(join(space.folder, 's.html'), 'utf8')));
    assert.match(source('src/my notes.md').shown(), /\/src\/my%20notes\.md"/);
    assert.match(source('a.ts:7', join(repo, 'src')).shown(), /\/src\/a\.ts\?plain=1#L7-L7"/);
  });
  test('stay plain text when GitHub has no such version', () => {
    const plain = place => assert.match(source(place).shown(), new RegExp(`<li>${place}</li>`));
    plain('.env');
    writeFileSync(join(repo, 'src/b.ts'), 'new\n');
    plain('src/b.ts:1');
    git('add', 'src/b.ts'); git('commit', '-m', 'y');
    plain('src/b.ts:1');
    assert.match(source('src/a.ts:1').shown(), /<a /, 'a.ts has not changed since the push');
    pushed();
    assert.match(source('src/b.ts:1').shown(), /<a /);
    git('update-index', '--assume-unchanged', 'src/b.ts');
    writeFileSync(join(repo, 'src/b.ts'), 'changed\n');
    plain('src/b.ts:1');
    for (const host of ['https://example.com', 'https://notgithub.com', 'https://example.com/github.com', 'github.com']) {
      git('remote', 'set-url', 'origin', `${host}/some-one/a.repo.git`);
      plain('src/a.ts:1');
    }
    git('remote', 'set-url', 'origin', 'git@github.com:some-one/a.repo.git');
    assert.match(source('src/a.ts:1').shown(), /github\.com\/some-one\/a\.repo\/blob/);
    writeFileSync(join(space.folder, 'loose.ts'), 'x\n');
    assert.match(source('loose.ts:1', space.folder).shown(), /<li>loose\.ts:1<\/li>/, 'without a repository');
  });
  test('work for files with unusual names', () => {
    const names = ['café.ts', 'a[1].ts', 'a1.ts', 'end '];
    for (const name of names) writeFileSync(join(repo, name), `${name}\n`);
    git('add', '.'); git('commit', '-m', 'names'); pushed();
    for (const name of names) assert.ok(source(name).shown().includes(`/blob/${git('rev-parse', 'HEAD')}/${encodeURIComponent(name)}"`), name);
  });
  test('stay plain text when Git changes the file on the way in', () => {
    git('config', 'filter.cut.clean', 'sed 1d');
    writeFileSync(join(repo, '.gitattributes'), 'cut.ts filter=cut\n');
    writeFileSync(join(repo, 'cut.ts'), 'local\none\ntwo\n');
    git('add', '.'); git('commit', '-m', 'cut'); pushed();
    assert.match(source('cut.ts:3').shown(), /<li>cut\.ts:3<\/li>/);
  });
  test('stay inside the folder', () => {
    writeFileSync(join(space.folder, 'outside.ts'), 'x\n');
    symlinkSync(join(space.folder, 'outside.ts'), join(repo, 'link.ts'));
    mkdirSync(join(space.folder, 'repo-two'));
    writeFileSync(join(space.folder, 'repo-two/c.ts'), 'x\n');
    execFileSync('mkfifo', [join(space.folder, 'outside-pipe')]); // would hang if it was read
    for (const path of ['../outside.ts', 'link.ts', '../repo-two/c.ts', '../outside-pipe', '..']) assert.match(source(path).err, /is outside/, path);
    const other = join(space.folder, 'REPO');
    if (!existsSync(other)) return; // upper and lower case are different here
    symlinkSync(join(other, 'src/a.ts'), join(repo, 'case.ts'));
    for (const folder of [repo, other]) assert.equal(source('case.ts:1', folder).status, 0, folder);
  });
  test('have to be files with lines, and a list of them has no gaps', () => {
    execFileSync('mkfifo', [join(repo, 'pipe')]);
    writeFileSync(join(repo, 'empty.ts'), '');
    assert.match(source('pipe').err, /pipe is not a file/);
    assert.match(source('empty.ts:1').err, /has 0 lines/);
    const { err } = canvas('check', space.file('s.canvas', page('Diagram([b], [])\nb = Box("B", "service", null, {source: [null]})')), '--repo', repo);
    assert.match(err, /^[^\n]*null can't be in a list\n$/);
  });
  test('that are wrong are all named at once, with their lines', () => {
    for (const command of ['check', 'draw']) {
      const { status, err } = canvas(command, space.file('s.canvas', boxes(['none.ts', 'src/a.ts:70-90', 'src', 'src/a.ts:9-3', 'src/a.ts:0', 'src/a.ts:x'])), '--repo', repo);
      assert.equal(status, 1);
      const lines = err.trim().split('\n');
      assert.equal(lines.length, 6, err);
      [/:3: Box: none\.ts is not a file in/, /:4: .*has 80 lines, so 70-90/, /:5: .*src is not a file/, /:6: .*9-3 does not exist/, /:7: .*0-0 does not exist/, /:8: .*not a place in code/].forEach((reason, i) => assert.match(lines[i], reason));
    }
  });
});
