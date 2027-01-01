/* Editing in a real browser: hide, restore, edit, copy, save, reopen, and hostile text. */
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { copyFileSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { afterAll, beforeAll, describe, setDefaultTimeout, test } from 'bun:test';
import { addTo } from '../src/add.mjs';
import { findBrowser, openBrowser } from '../../../tests/browser.mjs';
import { BROWSER_TIMEOUT, local, SAMPLE } from './helpers.mjs';

const SHOTS = process.env.SHOTS; // a folder to leave screenshots in
const guide = readFileSync(local('../../../skills/jonasw/html-communication/glossary-links.md'), 'utf8');
const glossary = `<style>${/```css\n([^]*?)```/.exec(guide)[1]}</style>\n${/```html\n(<script>[^]*?<\/script>)\n```/.exec(guide)[1]}`;
let folder, browser, report;

setDefaultTimeout(BROWSER_TIMEOUT);
describe.skipIf(!findBrowser())('editing in a browser', () => {
beforeAll(async () => {
  folder = mkdtempSync(join(tmpdir(), 'redline-edit-'));
  report = join(folder, 'sample report.html');
  writeFileSync(report, readFileSync(SAMPLE, 'utf8').replace('</body>', () => `${glossary}\n</body>`));
  execFileSync(local('../redline'), ['add', report]);
  browser = await openBrowser();
}, BROWSER_TIMEOUT);
afterAll(async () => { await browser?.close(); rmSync(folder, { recursive: true, force: true }); });

const block = (page, id) => page.run(id => window.Redline.list().find(b => b.id === id), id);
const shown = (page, id) => page.run(id => { const b = document.getElementById(id) ?? [...document.querySelectorAll('main *')].find(e => e.textContent.startsWith(id)); return b.getClientRects().length > 0; }, id);
async function open(options, file = report) {
  const page = await browser.page({ ...options, downloads: mkdtempSync(join(folder, 'down-')) });
  await page.go(pathToFileURL(file).href);
  return page;
}
const shot = async (page, name) => { if (SHOTS) writeFileSync(join(SHOTS, `${name}.png`), await page.shot()); };
const controls = page => page.run(() => [...document.querySelectorAll('.rl-layer button, .rl-tools, .rl-on, .rl-edited')].filter(e => !e.closest('[hidden]') && e.getClientRects().length).map(e => e.className));
const sentence = page => page.run(() => document.querySelector('.rl-sentence')?.textContent ?? null);
const healthy = page => { assert.deepEqual(page.errors, []); assert.deepEqual(page.dialogs, []); };

for (const [name, size] of [['wide', { width: 1280, height: 850 }], ['narrow', { width: 390, height: 800, touch: true }]]) {
  test(`${name}: a reader hides, restores, edits, saves and reopens`, async () => {
    const downloads = mkdtempSync(join(folder, 'saved-'));
    const page = await browser.page({ ...size, downloads });
    await page.go(pathToFileURL(report).href);
    if (!size.touch) await page.hover('p', 'The queue starts at 8:10 and is gone by 9:05.');
    assert.deepEqual(await controls(page), ['rl-mode'], 'while reading there is only the pencil');
    await shot(page, `${name}-0-read`);
    await page.click('.rl-mode');
    const pick = async (selector, text) => (size.touch ? page.click(selector, text) : page.hover(selector, text));

    // Hiding a heading hides its section, and Undo brings it back.
    await pick('h2', 'Options');
    const near = await page.run(() => { const t = document.querySelector('.rl-tools').getBoundingClientRect(), b = document.getElementById('options').getBoundingClientRect(); return t.bottom >= b.top && t.top <= b.bottom && t.right <= innerWidth; });
    assert.equal(near, true, 'the buttons are at the block');
    await shot(page, `${name}-1-select`);
    await page.click('.rl-tools button', '×');
    assert.equal(await shown(page, 'options'), false);
    assert.equal(await shown(page, 'Both options keep'), false);
    assert.equal(await shown(page, 'Words used here'), true, 'the next section stays');
    await shot(page, `${name}-2-hidden`);
    await page.click('.rl-toast button', 'Undo');
    assert.equal(await shown(page, 'options'), true);

    // Hide the callout, then edit a paragraph and the table.
    await pick('aside p', 'The numbers come from four weekday mornings.');
    await page.click('.rl-tools button', 'Box');
    await page.click('.rl-tools button', '×');
    assert.equal(await shown(page, 'The numbers come'), false);
    await pick('p', 'The queue starts at 8:10 and is gone by 9:05.');
    await page.click('.rl-tools button', 'Edit');
    await page.run(() => document.querySelector('.rl-editor textarea').select());
    await page.type('The queue starts at **8:15**.');
    await shot(page, `${name}-3-edit`);
    await page.click('.rl-editor button', 'Keep');
    assert.equal(await page.run(() => [...document.querySelectorAll('h2 + p')][0].innerHTML), 'The queue starts at <strong>8:15</strong>.');
    await pick('td', 'Kettle');
    await page.click('.rl-tools button', 'Edit');
    await page.run(() => { const t = document.querySelector('.rl-editor textarea'); t.value = t.value.replace('Kettle | 7\n', '').replace('Order | 1', 'Order | 2\nPay | 1'); });
    await page.click('.rl-editor button', 'Keep');
    const rows = () => page.run(() => [...document.querySelectorAll('table tr')].map(r => [...r.cells].map(c => c.textContent + (c.className ? `.${c.className}` : '')).join(' ')));
    assert.deepEqual(await rows(), ['Step Minutes.num', 'Order 2.num', 'Pay 1.num', 'Steeping 3.num']);

    // The hidden box is still there for whoever wants it back.
    await page.click('.rl-bar button', 'Show hidden');
    assert.equal(await shown(page, 'The numbers come'), true);
    await page.click('.rl-bar button', 'Put hidden away');

    const edits = await page.run(() => window.Redline.describe());
    assert.match(edits, /Hide \[aside-not-checked-weekends-because-the\]: box “Not checked/);
    assert.match(edits, /- The queue starts at 8:10 and is gone by 9:05\.\n\+ The queue starts at \*\*8:15\*\*\./);
    await page.run(() => { navigator.clipboard.writeText = async text => { window.copied = text; }; });
    await page.click('.rl-bar button', 'Copy edits');
    assert.equal(await page.until(() => window.copied), edits);

    // A browser that can't write files downloads the page instead.
    await page.run(() => { delete window.showSaveFilePicker; window.showSaveFilePicker = undefined; });
    await page.click('.rl-bar button', 'Save file');
    await page.until(() => /^Look in your downloads for/.test(document.querySelector('.rl-toast').textContent));
    let file;
    for (let i = 0; i < 100 && !file; i++) { file = readdirSync(downloads).find(f => f.endsWith('.html')); await new Promise(r => setTimeout(r, 30)); }
    assert.ok(file, 'the browser downloaded the file');
    const saved = readFileSync(join(downloads, file), 'utf8');
    assert.doesNotMatch(saved, /<div class="rl-|class="gloss-(link|term|back)| contenteditable="/, 'no controls and no glossary marks in the file');
    assert.equal(saved.match(/<script/g).length, 2);
    healthy(page);

    // Reopened by someone else, whose browser knows nothing about the edits.
    const copy = join(folder, `${name}.html`);
    copyFileSync(join(downloads, file), copy);
    const again = await open(size, copy);
    assert.equal(await shown(again, 'The numbers come'), false);
    assert.equal(await again.run(() => document.querySelectorAll('table tr').length), 4);
    assert.equal(await again.run(() => document.querySelector('.rl-bar > span').textContent), '3 edits');
    assert.equal(await again.run(() => window.Redline.describe()).then(d => d.split('\n\n').sort().join()), edits.split('\n\n').sort().join());
    assert.ok(await again.run(() => window.Redline.html()) === saved, 'saving again changes nothing');
    await shot(again, `${name}-4-reopened`);
    assert.deepEqual(await controls(again), ['rl-mode'], 'a saved file opens for reading');
    await again.click('.rl-mode');
    await again.click('.rl-bar button', 'Reset');
    assert.equal(await shown(again, 'The numbers come'), true);
    assert.deepEqual(await again.run(() => [...document.querySelectorAll('table tr')].map(r => r.textContent)), ['StepMinutes', 'Order1', 'Kettle7', 'Steeping3']);
    assert.equal(await again.run(() => document.documentElement.scrollWidth <= innerWidth), true, 'nothing sticks out sideways');
    healthy(again);
  });
}

for (const [name, size] of [['mouse', {}], ['touch', { width: 390, height: 800, touch: true }]]) {
  test(`${name}: twice on a sentence edits only that sentence, while reading`, async () => {
    const page = await open(size);
    const height = () => page.run(() => document.querySelector('main').offsetHeight);
    const lead = () => page.run(() => document.querySelector('.meta + p').innerHTML);
    const [first, tall] = [await lead(), await height()];
    await page.double('waiting for');
    assert.equal(await sentence(page), 'Seven of them are spent waiting for the kettle, not for the staff.');
    if (!size.touch) assert.equal(await height(), tall, 'nothing moves');
    await shot(page, `${name}-sentence`);
    await page.key('Escape');
    assert.equal(await lead(), first);

    // Typing lands where the click was, also behind bold text. Enter keeps it.
    await page.double('minutes');
    assert.equal(await sentence(page), 'Between 8 and 9 a guest waits **eleven minutes** for a pot.');
    await page.type('X');
    assert.match(await sentence(page), /eleven minX?uX?tX?es|eleven mi?nX?utes/);
    await page.key('Enter');
    assert.match(await lead(), /<strong>eleven \w*X\w*<\/strong> for a pot\. Seven of them .*<a href="#options">the options<\/a>\.$/);
    assert.deepEqual((await controls(page)).filter(c => c !== ''), ['rl-mode rl-unsaved'], 'back to reading, with a dot for the unsaved edit');
    await page.click('.rl-toast button', 'Undo');
    assert.equal(await lead(), first);

    // Going elsewhere keeps the edit. Items and cells work the same way.
    await page.double('two small');
    await page.run(() => getSelection().selectAllChildren(document.querySelector('.rl-sentence')));
    await page.type('three small');
    await page.double('Kettle');
    assert.equal(await sentence(page), 'Kettle');
    await page.type('!');
    await page.key('Enter');
    assert.equal((await block(page, 'ul-the-kettle-boils-nine-times')).text, '- The kettle boils nine times an hour.\n- Each boil fills three pots:\n  - one large\n  - three small\n- Nobody refills it `before` it is empty.');
    assert.match((await block(page, 'table-step-minutes-order-1-kettle')).text, /\nK\w*!\w* \| 7\n/);

    // Emptied, a sentence or an item goes; a whole paragraph stays.
    for (const word of ['one large', 'Seven of', 'gone by']) {
      await page.double(word);
      await page.run(() => getSelection().selectAllChildren(document.querySelector('.rl-sentence')));
      await page.key('Delete');
      await page.key('Enter');
    }
    assert.doesNotMatch((await block(page, 'ul-the-kettle-boils-nine-times')).text, /one large/);
    assert.match(await lead(), /for a pot\. A second kettle/);
    assert.equal(await shown(page, 'The queue starts at 8:10'), true);

    // Links and code behave as on any page; a styled line says why nothing happens.
    await page.double('wait = order');
    assert.equal(await sentence(page), null);
    await page.double('This line has');
    assert.equal(await sentence(page), null);
    assert.match(await page.run(() => document.querySelector('.rl-toast').textContent), /only be hidden/);
    healthy(page);
  });
}

test('switching modes leaves the page where it is', async () => {
  const page = await open();
  await page.run(() => scrollTo(0, 420));
  const place = () => page.run(() => [scrollY, document.querySelector('main').offsetHeight].join());
  const before = await place();
  await page.key('e');
  assert.equal(await page.run(() => document.querySelectorAll('.rl-on').length), 1);
  assert.equal(await place(), before);
  await page.double('Both options');
  assert.equal(await sentence(page), 'Both options keep the menu as it is.', 'the same double click works in edit mode');
  await page.type('e');
  assert.match(await sentence(page), /e/, 'an e in a sentence is just an e');
  await page.key('Escape');
  await page.key('e');
  assert.deepEqual((await controls(page)), ['rl-mode']);
  assert.equal(await page.run(() => document.querySelector('main').offsetHeight), +before.split(',')[1]);
  healthy(page);
});

test('everything works from the keyboard', async () => {
  const page = await open();
  await page.key('Tab');
  assert.equal(await page.run(() => document.activeElement.className), 'rl-mode', 'the first tab stop');
  await page.key('Enter');
  assert.equal(await page.run(() => document.activeElement.tagName), 'H1');
  for (let i = 0; i < 2; i++) await page.key('ArrowDown');
  await page.key('Enter');
  assert.match(await page.run(() => document.activeElement.value), /^Between 8 and 9 a guest waits \*\*eleven minutes\*\*.*\[the options\]\(#options\)\.$/);
  await page.run(() => document.activeElement.setSelectionRange(0, 7));
  await page.type('From');
  await page.key('Enter', 4);
  assert.match(await page.run(() => document.activeElement.textContent), /^From 8 and 9/);
  await page.key('o');
  assert.match(await page.run(() => document.activeElement.textContent), /^Between 8/);
  await page.key('ArrowDown'); // the callout
  await page.key('ArrowDown'); // its first paragraph
  await page.key('ArrowLeft');
  assert.equal(await page.run(() => document.activeElement.tagName), 'ASIDE');
  await page.key('Delete');
  assert.equal(await shown(page, 'The numbers come'), false);
  assert.equal(await page.run(() => document.activeElement.textContent), 'What we saw', 'the next block takes over');
  await page.key('z');
  assert.equal(await shown(page, 'The numbers come'), true);
  await page.key('Escape');
  assert.equal(await page.run(() => document.activeElement.className), 'rl-mode');
  healthy(page);
});

test('a draft survives closing the page, and is dropped once the edits are in the report', async () => {
  const file = join(folder, 'draft.html');
  copyFileSync(report, file);
  const page = await open({}, file);
  await page.run(() => { window.Redline.hide('aside-not-checked-weekends-because-the'); window.Redline.setText('p-both-options-keep-the-menu', 'The menu stays.'); });
  const reopen = async change => {
    writeFileSync(file, change(readFileSync(file, 'utf8')));
    const next = await browser.page({ context: page.context });
    await next.go(pathToFileURL(file).href);
    return next;
  };
  const kept = await reopen(html => html);
  assert.equal(await shown(kept, 'The menu stays.'), true);
  assert.equal(await shown(kept, 'The numbers come'), false);
  const moved = await reopen(html => html.replace('Both options keep the menu as it is.', 'Both options keep the menu as short.'));
  assert.equal(await shown(moved, 'Both options keep the menu as short.'), true, 'an edit never replaces text it was not made on');
  assert.equal(await moved.run(() => document.querySelector('.rl-bar > span').textContent), '2 edits, 1 no longer fits this version');
  assert.match(await moved.run(() => window.Redline.describe()), /made on another version/);
  const done = await reopen(html => html.replace(/<aside>[^]*?<\/aside>/, '').replace('<p>Both options keep the menu as short.', '<p data-redline-id="p-both-options-keep-the-menu">The menu stays.'));
  assert.equal(await done.run(() => window.Redline.describe().trim()), 'Edits to “Tea shop · Slow mornings”');
});

test('a hidden part that is missing from a new version is dropped only when it is gone', async () => {
  const file = join(folder, 'missing.html');
  copyFileSync(report, file);
  const first = await open({}, file), aside = 'aside-not-checked-weekends-because-the', queue = 'p-the-queue-starts-at-8';
  await first.run((...ids) => ids.forEach(id => window.Redline.hide(id)), aside, queue, 'options');
  const next = async change => {
    writeFileSync(file, change(readFileSync(file, 'utf8')));
    const page = await browser.page({ context: first.context });
    await page.go(pathToFileURL(file).href);
    const [edits, count] = await page.run(() => [window.Redline.describe(), document.querySelector('.rl-bar > span').textContent]);
    healthy(page);
    return { page, edits, count };
  };
  // Rewritten, it shows again, so the reader hears that the hide found nothing.
  const rewritten = await next(html => html.replace('<p>The queue starts at 8:10', '<p>By 9:05 the queue is gone; it starts at 8:10').replace('<h2 id="options">Options', '<h2>Choices'));
  assert.equal(await shown(rewritten.page, 'By 9:05'), true);
  assert.match(rewritten.edits, /^Hide \[p-the-queue-starts-at-8\] \(not found in this version of the report\)$/m);
  assert.match(rewritten.edits, /^Hide \[options\] \(not found/m);
  assert.match(rewritten.edits, /^Hide \[aside-[a-z-]+\]: box/m);
  assert.equal(rewritten.count, '3 edits, 2 no longer fit this version');
  // It stays in the draft, also after another edit, until it fits again.
  await rewritten.page.run(() => window.Redline.setText('p-both-options-keep-the-menu', 'The menu stays.'));
  const back = await next(html => html.replace('<p>By 9:05 the queue is gone; it starts at 8:10', '<p>The queue starts at 8:10').replace('<h2>Choices', '<h2 id="options">Options'));
  assert.equal(await shown(back.page, 'The queue starts'), false);
  assert.equal(back.count, '4 edits');
  // Deleted, there is nothing left to do.
  await back.page.run(() => window.Redline.undo() ?? window.Redline.hide('aside-not-checked-weekends-because-the'));
  const done = await next(html => html.replace(/<aside>[^]*?<\/aside>/, '').replace(/ *<p>The queue starts[^]*?<\/p>\n/, ''));
  assert.doesNotMatch(done.edits, /aside|queue/);
  assert.match(done.edits, /^Hide \[options\]: section/m);
  // Without its heading a section is still there.
  const headless = await next(html => html.replace('<h2 id="options">Options</h2>', ''));
  assert.match(headless.edits, /^Hide \[options\] \(not found/m);
});

test('edits follow their blocks into any new version, or are listed as not found', async () => {
  // Blocks that begin alike, some of them the same, at random deleted, moved, added and rewritten.
  let seed = 7;
  const random = n => { seed = (seed * 48271) % 2147483647; return seed % n; };
  const file = join(folder, 'versions.html'), alike = n => `<p>All of these begin alike, number ${n}.</p>`;
  const write = lines => { writeFileSync(file, `<!doctype html><title>V</title><body><main>${lines.join('')}</main></body>`); addTo(file); };
  for (let round = 0; round < 25; round++) {
    const lines = Array.from({ length: 7 }, (_, i) => (random(4) ? alike(random(3) ? i : 0) : `<p>Own words ${i} here.</p>`));
    write(lines);
    const page = await open({}, file), pick = random(lines.length), other = (pick + 1 + random(lines.length - 1)) % lines.length;
    await page.run((a, b) => { const all = window.Redline.list(); window.Redline.hide(all[a].id); window.Redline.setText(all[b].id, 'All of these begin alike, but mine.'); }, pick, other);
    const next = [...lines], [gone] = next.splice(random(next.length), 1);
    if (random(2)) next.splice(random(next.length + 1), 0, random(2) ? alike(90 + round) : '<p>Something new.</p>');
    if (random(3) === 0) next.push(next.shift());
    write(next);
    const again = await browser.page({ context: page.context });
    await again.go(pathToFileURL(file).href);
    const { hidden, says, edits } = await again.run(() => ({ hidden: window.Redline.list().filter(b => b.hidden).map(b => b.words), says: window.Redline.list().filter(b => b.text.endsWith('but mine.')).map(b => b.words), edits: window.Redline.describe() }));
    const about = `${round}: hide ${lines[pick]}, change ${lines[other]}\n${lines.join('\n')}\n->\n${next.join('\n')}\n${edits}`;
    const plain = html => html.replace(/<[^>]*>/g, ''), count = (all, one) => all.filter(l => l === one).length;
    for (const text of hidden) assert.equal(text, plain(lines[pick]), `only what was hidden is hidden. ${about}`);
    for (const text of says) assert.equal(text, plain(lines[other]), `only what was changed is changed. ${about}`);
    if (!hidden.length && !/^Hide .*not found/m.test(edits)) assert.ok(gone === lines[pick] && count(next, gone) < count(lines, gone), `a hide is dropped only for a deleted block. ${about}`);
    assert.match(edits, /^Change /m, about);
    healthy(again);
    await Promise.all([page.close(), again.close()]);
  }
});

test('a saved list or table gives back what each line was', async () => {
  const file = join(folder, 'lines.html');
  const list = '<ul>\n<li id="first" class="a">One</li>\n<li class="b" title="t">Two</li>\n</ul>', table = '<table><tbody><tr id="r1" class="x"><td class="n">1</td><td>a</td></tr><tr class="y"><td>2</td><td>b</td></tr></tbody></table>';
  writeFileSync(file, `<!doctype html><title>Lines</title><body><main>${list}${table}</main></body>`);
  execFileSync(local('../redline'), ['add', file]);
  const page = await open({}, file);
  const html = await page.run(() => { window.Redline.setText('ul-one-two', '- Two'); window.Redline.setText('table-1-a-2-b', '2 | b'); return window.Redline.html(); });
  writeFileSync(file, html);
  assert.equal(await (await open({}, file)).run(() => window.Redline.html()), html, 'saving again changes nothing');
  execFileSync(local('../redline'), ['add', file]);
  assert.equal(readFileSync(file, 'utf8').match(/<style data-redline/g).length, 1, 'a saved page is updated, not doubled');
  const again = await open({}, file);
  const main = () => again.run(() => document.querySelector('main').innerHTML.replace(/ (class|data-redline-id|tabindex)="(|rl-[^"]*|ul-one-two|table-1-a-2-b)"/g, ''));
  assert.equal(await main(), '<ul><li class="b" title="t">Two</li></ul><table><tbody><tr class="y"><td>2</td><td>b</td></tr></tbody></table>');
  assert.equal(await again.run(() => document.querySelectorAll('template').length), 0);
  await again.run(() => { window.Redline.setText('ul-one-two', '- One\n- Two'); window.Redline.setText('table-1-a-2-b', '1 | a\n2 | b'); });
  assert.equal((await main()).replace(/\n/g, ''), (list + table).replace(/\n/g, ''));
  assert.doesNotMatch(await again.run(() => window.Redline.html()), /<template data|data-redline-was="/);
  // An original that doesn't match its text is not used.
  writeFileSync(file, html.replace('class="a">One</li>', 'class="a">Else</li>'));
  const forged = await open({}, file);
  await forged.run(() => window.Redline.setText('ul-one-two', '- One\n- Two'));
  assert.doesNotMatch(await forged.run(() => document.querySelector('main').textContent), /Else/);
  healthy(again);
  healthy(forged);
});

test('Save keeps track of what is in the file', async () => {
  const page = await open();
  await page.run(() => {
    window.files = [];
    window.showSaveFilePicker = async () => ({ name: 'x.html', createWritable: async () => ({ write: async html => { await new Promise(r => { window.finish = r; }); window.files.push(html); }, close: async () => {} }) });
    window.Redline.hide('options');
  });
  const saveIt = async () => {
    await page.click('.rl-bar button', 'Save file');
    await page.until(() => window.finish);
  };
  const saved = async n => { await page.run(() => { window.finish(); window.finish = null; }); await page.until(n => window.files.length === n && /^Saved/.test(document.querySelector('.rl-toast').textContent), n); };
  const dot = async () => { await page.key('e'); const on = await page.run(() => !!document.querySelector('.rl-unsaved')); await page.key('e'); return on; };
  await page.click('.rl-mode');
  // An edit made while the file is being written is not in it.
  await saveIt();
  await page.run(() => window.Redline.setText('p-the-queue-starts-at-8', 'Later.'));
  await saved(1);
  assert.doesNotMatch(await page.run(() => window.files[0]), /Later\./);
  assert.equal(await dot(), true);
  await saveIt();
  await saved(2);
  assert.equal(await dot(), false);
  // Taking the last edit back leaves it in the file, so there is still something to save.
  await page.run(() => { window.Redline.restore('options'); window.Redline.setText('p-the-queue-starts-at-8', 'The queue starts at 8:10 and is gone by 9:05.'); });
  assert.equal(await dot(), true);
  await saveIt();
  await saved(3);
  assert.doesNotMatch(await page.run(() => window.files[2]), /data-redline-(was|hide)=/);
  assert.equal(await page.run(() => [...document.querySelectorAll('.rl-bar button')].filter(b => !b.hidden).length), 1);
  healthy(page);
});

test('a page in an older encoding is saved as UTF-8 and says so', async () => {
  for (const meta of ['<meta charset="windows-1252">', '<meta http-equiv="Content-Type" content="text/html; charset=iso-8859-1">', '']) {
    const file = join(folder, 'old encoding.html');
    writeFileSync(file, Buffer.from(`<!doctype html><html><head><title>Caf\xe9</title>${meta}</head><body><p>caf\xe9 one</p><p>two</p></body></html>`, 'latin1'));
    execFileSync(local('../redline'), ['add', file]);
    const page = await open({}, file);
    const html = await page.run(() => { window.Redline.hide('p-two'); return window.Redline.html(); });
    writeFileSync(file, html);
    const again = await open({}, file);
    assert.deepEqual(await again.run(() => [document.characterSet, document.title, document.querySelector('p').textContent]), ['UTF-8', 'Café', 'café one'], meta);
    assert.equal(await again.run(() => window.Redline.html()), html, 'saving again changes nothing');
  }
});

describe('hostile text', () => {
  const ATTACKS = [
    '<img src=x onerror="alert(1)">', '<script>alert(1)</script>', '</textarea><script>alert(1)</script>', '--><script>alert(1)</script>',
    '"><svg onload=alert(1)>', '[click](javascript:alert(1))', '[click](JaVaScRiPt:alert(1))', '[click](\u0001javascript:alert(1))', '[click](java\u0001script:alert(1))',
    '[click](data:text/html,<script>alert(1)</script>)', '[click](vbscript:x)', '**<iframe srcdoc="<script>alert(1)</script>">**', '`<style>*{display:none}</style>`',
    '[x](https://example.com/"onmouseover="alert(1))', '&lt;img src=x onerror=alert(1)&gt;',
  ];
  const inspect = page => page.run(() => {
    const links = [...document.querySelectorAll('main a[href]')];
    for (const a of links) if (/click|x/.test(a.textContent) && !a.getAttribute('href').startsWith('http')) a.click();
    return {
      elements: document.querySelectorAll('main :is(script, img, iframe, style), main svg:not([viewBox])').length,
      handlers: [...document.querySelectorAll('*')].flatMap(e => e.getAttributeNames()).filter(n => n.startsWith('on')).length,
      links: links.filter(a => /^(javascript|data|vbscript|file):/i.test(a.protocol) && !a.getAttribute('href').startsWith('#')).length,
      scripts: document.scripts.length,
    };
  });
  const clean = { elements: 0, handlers: 0, links: 0, scripts: 2 };

  test('an edit never becomes markup, on the page or in the saved file', async () => {
    const page = await open();
    for (const id of ['p-the-queue-starts-at-8', 'ul-the-kettle-boils-nine-times', 'pre-wait-order-boil-steep-1', 'h2-what-we-saw', 'figcaption-one-pot-eleven-minutes-the', 'table-step-minutes-order-1-kettle']) {
      for (const text of ATTACKS) {
        await page.run((id, text) => window.Redline.setText(id, id.startsWith('table') ? `${text.replaceAll('|', '')} | 1` : text), id, text);
        assert.deepEqual(await inspect(page), clean, `${id}: ${text}`);
      }
    }
    // Every paragraph gets one of them, then the file is saved and opened.
    const html = await page.run(attacks => {
      window.Redline.list().filter(b => b.kind === 'text' && b.text !== null).forEach((b, i) => window.Redline.setText(b.id, attacks[i % attacks.length] + attacks[(i + 6) % attacks.length]));
      return window.Redline.html();
    }, ATTACKS);
    const file = join(folder, 'attacked.html');
    writeFileSync(file, html);
    const again = await open({}, file);
    assert.deepEqual(await inspect(again), clean);
    assert.ok(await again.run(() => window.Redline.html()) === html, 'saving again changes nothing');
    healthy(page);
    healthy(again);
  });

  test('a sentence never becomes markup', async () => {
    const page = await open();
    for (const text of ATTACKS) {
      await page.double('gone by');
      await page.run(() => getSelection().selectAllChildren(document.querySelector('.rl-sentence')));
      await page.paste(text);
      assert.equal(await sentence(page), text.replace(/\s+/g, ' '));
      await page.key('Enter');
      assert.deepEqual(await inspect(page), clean, text);
      await page.run(() => window.Redline.undo());
    }
    healthy(page);
  });

  test('pasted HTML arrives as text', async () => {
    const page = await open();
    await page.click('.rl-mode');
    await page.hover('p', 'The queue starts at 8:10 and is gone by 9:05.');
    await page.click('.rl-tools button', 'Edit');
    await page.run(() => document.activeElement.select());
    await page.paste('<img src=x onerror=alert(1)><b>bold</b>');
    assert.equal(await page.run(() => document.activeElement.value), '<img src=x onerror=alert(1)><b>bold</b>');
    await page.click('.rl-editor button', 'Keep');
    assert.deepEqual(await inspect(page), clean);
    healthy(page);
  });

  test('a made-up draft or a made-up saved file cannot smuggle markup or break the page', async () => {
    const page = await open();
    await page.run(() => {
      const key = `redline:${location.pathname}:${document.title}`;
      const bad = [['p-the-queue-starts-at-8', { was: 'The queue starts at 8:10 and is gone by 9:05.', now: '<img src=x onerror=alert(1)>' }], ['__proto__', { hide: true }], ['options', { was: 5, now: {} }], ['table-step-minutes-order-1-kettle', { was: 'x', now: '|' }]];
      localStorage.setItem(key, JSON.stringify({ files: ['[]'], changes: JSON.stringify(bad) }));
    });
    const next = await browser.page({ context: page.context });
    await next.go(pathToFileURL(report).href);
    assert.deepEqual(await inspect(next), clean);
    assert.equal(await shown(next, '<img src=x'), true);
    healthy(next);
    const file = join(folder, 'forged.html');
    writeFileSync(file, readFileSync(report, 'utf8').replace('<p>The queue', '<p data-redline-id="x" data-redline-was="<img src=x onerror=alert(1)>">The queue').replace('<table>', '<table data-redline-was="no table">'));
    const forged = await open({}, file);
    await forged.click('.rl-mode');
    await forged.click('.rl-bar button', 'Reset');
    assert.deepEqual(await inspect(forged), clean);
    healthy(forged);
  });
});

test('text that editing would damage is only offered for hiding', async () => {
  const page = await open();
  const texts = Object.fromEntries((await page.run(() => window.Redline.list())).map(b => [b.id, b.text]));
  assert.equal(texts['p-this-line-has-a-styled'], null);
  assert.equal(texts['ul-the-kettle-boils-nine-times'], '- The kettle boils nine times an hour.\n- Each boil fills three pots:\n  - one large\n  - two small\n- Nobody refills it `before` it is empty.');
  assert.equal(texts['ol-buy-a-second-kettle-start'], '1. Buy a second kettle.\n2. Start the first boil at 7:50.');
  // Nested lists, stars and brackets that mean nothing, and glossary rows survive an edit.
  await page.run(() => window.Redline.setText('ul-the-kettle-boils-nine-times', '- 5 * 3 and [a] stay\n- top\n  1. deep\n    - deeper'));
  assert.equal(await page.run(() => document.querySelector('main > ul').innerHTML), '<li>5 * 3 and [a] stay</li><li>top<ul><li>deep<ul><li>deeper</li></ul></li></ul></li>');
  assert.equal((await block(page, 'ul-the-kettle-boils-nine-times')).text, '- 5 * 3 and [a] stay\n- top\n  - deep\n    - deeper');
  await assert.rejects(page.run(() => window.Redline.setText('table-step-minutes-order-1-kettle', 'a | b\nc')), /Line 2 has 1 cells, but this table has 2 columns/);
  await assert.rejects(page.run(() => window.Redline.setText('options', ' ')), /Hide the block instead/);
});

test('in a sandboxed frame as tall as the report, as in T3 Code', async () => {
  // The frame answers questions, because a sandboxed page can't be read from outside.
  const talk = '<script>addEventListener("message", async e => parent.postMessage(await eval(e.data) ?? null, "*"))</script></body>';
  const outer = '<!doctype html><body style="margin:0"><div style="height:600px"></div><iframe src="/Name%20of%20the%20thread.html" sandbox="allow-scripts allow-forms allow-popups allow-downloads" style="width:728px;height:1500px;border:0"></iframe><div style="height:600px"></div>';
  const server = createServer((q, a) => a.setHeader('content-type', 'text/html; charset=utf-8').end(q.url === '/' ? outer : readFileSync(report, 'utf8').replace(/<\/body>(?![^]*<\/body>)/, () => talk)));
  await new Promise(done => server.listen(0, '127.0.0.1', done));
  try {
    const downloads = mkdtempSync(join(folder, 'frame-'));
    const page = await browser.page({ width: 760, height: 800, scale: 1, downloads });
    await page.go(`http://127.0.0.1:${server.address().port}/`);
    const ask = (fn, ...args) => page.run(code => new Promise(done => {
      addEventListener('message', e => done(e.data), { once: true });
      document.querySelector('iframe').contentWindow.postMessage(code, '*');
    }), `(${fn})(...${JSON.stringify(args)})`);
    const said = () => ask(() => document.querySelector('.rl-toast > div').textContent);

    // Wherever the reader has scrolled to, the pencil is in the corner of the screen.
    for (const y of [200, 700, 1100]) {
      await page.run(y => scrollTo(0, y), y);
      let at;
      for (let i = 0; i < 80; i++) {
        at = await ask(() => document.querySelector('.rl-mode').getBoundingClientRect().bottom) + await page.run(() => document.querySelector('iframe').getBoundingClientRect().top);
        if (Math.abs(at - 784) < 2) break;
        await new Promise(r => setTimeout(r, 25));
      }
      assert.ok(Math.abs(at - 784) < 2, `at ${y} the pencil ends at ${at} of 800`);
    }
    await ask(() => window.Redline.hide('options'));
    assert.match(await said(), /can’t keep edits, so save the file before you leave/);
    await ask(() => { document.querySelector('.rl-mode').click(); [...document.querySelectorAll('.rl-bar button')].find(b => b.textContent === 'Save file').click(); });
    let file;
    for (let i = 0; i < 100 && !file; i++) { file = readdirSync(downloads).find(f => f.endsWith('.html')); await new Promise(r => setTimeout(r, 30)); }
    assert.equal(file, 'Tea-shop-Slow-mornings.html', 'the report’s own name, not the frame’s');
    assert.equal(await said(), 'Look in your downloads for Tea-shop-Slow-mornings.html. Hidden parts are still in it and can be restored.');
    if (SHOTS) await shot(page, 'frame');
  } finally { server.closeAllConnections(); server.close(); }
});

test('a page from elsewhere, with other names or other values for its colors', async () => {
  for (const [name, style] of [['plain', ''], ['values that are no colors', ':root { --bg: 0 0% 100%; --fg: 222 47% 11%; --accent: 210 40% 96%; --surface: none; --line: 1px; }']]) {
    const file = join(folder, 'elsewhere.html');
    writeFileSync(file, `<!doctype html><title>Else</title><style>${style}</style><body><div class="card"><p>One thing. Another thing.</p></div></body>`);
    execFileSync(local('../redline'), ['add', file]);
    const page = await open({}, file);
    await page.click('.rl-mode');
    await page.hover('p');
    const looks = await page.run(() => ['.rl-tools button', '.rl-mode'].map(s => { const c = getComputedStyle(document.querySelector(s)); return [c.color, c.backgroundColor, c.borderTopColor].join(' '); }));
    assert.deepEqual(looks, Array(2).fill('rgb(13, 13, 13) rgb(247, 247, 248) rgb(214, 214, 214)'), name);
    await page.click('.rl-tools button', 'Edit');
    await page.type('First. ');
    await page.click('.rl-editor button', 'Keep');
    assert.match(await page.run(() => document.querySelector('p').textContent), /First\./);
    healthy(page);
  }
});

test('without JavaScript the report and a saved copy read normally', async () => {
  const page = await open();
  await page.run(() => window.Redline.hide('aside-not-checked-weekends-because-the'));
  const file = join(folder, 'no-script.html');
  writeFileSync(file, await page.run(() => window.Redline.html()));
  const plain = await browser.page();
  await plain.call('Emulation.setScriptExecutionDisabled', { value: true });
  await plain.go(pathToFileURL(file).href);
  assert.equal(await shown(plain, 'The numbers come'), false);
  assert.equal(await shown(plain, 'What we saw'), true);
  assert.equal(await plain.run(() => document.querySelectorAll('.rl-layer').length), 0);
});
});
