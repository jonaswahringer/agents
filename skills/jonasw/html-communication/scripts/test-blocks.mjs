/* Report blocks in a real browser: hide, restore, edit, copy, save, reopen, and hostile text. */
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { copyFileSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { after, before, describe, test } from 'node:test';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { openBrowser } from './browser.mjs';

const here = path => fileURLToPath(new URL(path, import.meta.url));
const SHOTS = process.env.SHOTS; // a folder to leave screenshots in
const guide = readFileSync(here('../glossary-links.md'), 'utf8');
const glossary = `<style>${/```css\n([^]*?)```/.exec(guide)[1]}</style>\n${/```html\n(<script>[^]*?<\/script>)\n```/.exec(guide)[1]}`;
let folder, browser, report;

before(async () => {
  folder = mkdtempSync(join(tmpdir(), 'report-blocks-'));
  report = join(folder, 'sample report.html');
  writeFileSync(report, readFileSync(here('fixtures/sample-report.html'), 'utf8').replace('</body>', () => `${glossary}\n</body>`));
  execFileSync(here('add-fragment.sh'), [report]);
  browser = await openBrowser();
});
after(async () => { await browser?.close(); rmSync(folder, { recursive: true, force: true }); });

const block = (page, id) => page.run(id => window.ReportBlocks.list().find(b => b.id === id), id);
const shown = (page, id) => page.run(id => { const b = document.getElementById(id) ?? [...document.querySelectorAll('main *')].find(e => e.textContent.startsWith(id)); return b.getClientRects().length > 0; }, id);
async function open(options, file = report) {
  const page = await browser.page({ ...options, downloads: mkdtempSync(join(folder, 'down-')) });
  await page.go(pathToFileURL(file).href);
  return page;
}
const shot = async (page, name) => { if (SHOTS) writeFileSync(join(SHOTS, `${name}.png`), await page.shot()); };
const healthy = page => { assert.deepEqual(page.errors, []); assert.deepEqual(page.dialogs, []); };

for (const [name, size] of [['wide', { width: 1280, height: 850 }], ['narrow', { width: 390, height: 800, touch: true }]]) {
  test(`${name}: a reader hides, restores, edits, saves and reopens`, async () => {
    const downloads = mkdtempSync(join(folder, 'saved-'));
    const page = await browser.page({ ...size, downloads });
    await page.go(pathToFileURL(report).href);
    if (size.touch) await page.click('.rb-bar button', 'Edit');
    const pick = async (selector, text) => (size.touch ? page.click(selector, text) : page.hover(selector, text));

    // Hiding a heading hides its section, and Undo brings it back.
    await pick('h2', 'Options');
    const near = await page.run(() => { const t = document.querySelector('.rb-tools').getBoundingClientRect(), b = document.getElementById('options').getBoundingClientRect(); return t.bottom >= b.top && t.top <= b.bottom && t.right <= innerWidth; });
    assert.equal(near, true, 'the buttons are at the block');
    await shot(page, `${name}-1-select`);
    await page.click('.rb-tools button', '×');
    assert.equal(await shown(page, 'options'), false);
    assert.equal(await shown(page, 'Both options keep'), false);
    assert.equal(await shown(page, 'Words used here'), true, 'the next section stays');
    await shot(page, `${name}-2-hidden`);
    await page.click('.rb-toast button', 'Undo');
    assert.equal(await shown(page, 'options'), true);

    // Hide the callout, then edit a paragraph and the table.
    await pick('aside p', 'The numbers come from four weekday mornings.');
    await page.click('.rb-tools button', 'Box');
    await page.click('.rb-tools button', '×');
    assert.equal(await shown(page, 'The numbers come'), false);
    await pick('p', 'The queue starts at 8:10 and is gone by 9:05.');
    await page.click('.rb-tools button', 'Edit');
    await page.run(() => document.querySelector('.rb-editor textarea').select());
    await page.type('The queue starts at **8:15**.');
    await shot(page, `${name}-3-edit`);
    await page.click('.rb-editor button', 'Keep');
    assert.equal(await page.run(() => [...document.querySelectorAll('h2 + p')][0].innerHTML), 'The queue starts at <strong>8:15</strong>.');
    await pick('td', 'Kettle');
    await page.click('.rb-tools button', 'Edit');
    await page.run(() => { const t = document.querySelector('.rb-editor textarea'); t.value = t.value.replace('Kettle | 7\n', '').replace('Order | 1', 'Order | 2\nPay | 1'); });
    await page.click('.rb-editor button', 'Keep');
    const rows = () => page.run(() => [...document.querySelectorAll('table tr')].map(r => [...r.cells].map(c => c.textContent + (c.className ? `.${c.className}` : '')).join(' ')));
    assert.deepEqual(await rows(), ['Step Minutes.num', 'Order 2.num', 'Pay 1.num', 'Steeping 3.num']);

    // The hidden box is still there for whoever wants it back.
    await page.click('.rb-bar button', 'Show hidden');
    assert.equal(await shown(page, 'The numbers come'), true);
    await page.click('.rb-bar button', 'Put hidden away');

    const edits = await page.run(() => window.ReportBlocks.describe());
    assert.match(edits, /Hide \[aside-not-checked-weekends-because-the\]: box “Not checked/);
    assert.match(edits, /- The queue starts at 8:10 and is gone by 9:05\.\n\+ The queue starts at \*\*8:15\*\*\./);
    await page.run(() => { navigator.clipboard.writeText = async text => { window.copied = text; }; });
    await page.click('.rb-bar button', 'Copy edits');
    assert.equal(await page.until(() => window.copied), edits);

    // A browser that can't write files downloads the page instead.
    await page.run(() => { delete window.showSaveFilePicker; window.showSaveFilePicker = undefined; });
    await page.click('.rb-bar button', 'Save file');
    await page.until(() => /^Saved as/.test(document.querySelector('.rb-toast').textContent));
    let file;
    for (let i = 0; i < 100 && !file; i++) { file = readdirSync(downloads).find(f => f.endsWith('.html')); await new Promise(r => setTimeout(r, 30)); }
    assert.ok(file, 'the browser downloaded the file');
    const saved = readFileSync(join(downloads, file), 'utf8');
    assert.doesNotMatch(saved, /<div class="rb-|class="gloss-(link|term|back)|contenteditable/, 'no controls and no glossary marks in the file');
    assert.equal(saved.match(/<script/g).length, 2);
    healthy(page);

    // Reopened by someone else, whose browser knows nothing about the edits.
    const copy = join(folder, `${name}.html`);
    copyFileSync(join(downloads, file), copy);
    const again = await open(size, copy);
    assert.equal(await shown(again, 'The numbers come'), false);
    assert.equal(await again.run(() => document.querySelectorAll('table tr').length), 4);
    assert.equal(await again.run(() => document.querySelector('.rb-bar span').textContent), '3 edits');
    assert.equal(await again.run(() => window.ReportBlocks.describe()).then(d => d.split('\n\n').sort().join()), edits.split('\n\n').sort().join());
    assert.ok(await again.run(() => window.ReportBlocks.html()) === saved, 'saving again changes nothing');
    await shot(again, `${name}-4-reopened`);
    if (size.touch) await again.click('.rb-bar button', 'Edit');
    await again.click('.rb-bar button', 'Reset');
    assert.equal(await shown(again, 'The numbers come'), true);
    assert.deepEqual(await again.run(() => [...document.querySelectorAll('table tr')].map(r => r.textContent)), ['StepMinutes', 'Order1', 'Kettle7', 'Steeping3']);
    assert.equal(await again.run(() => document.documentElement.scrollWidth <= innerWidth), true, 'nothing sticks out sideways');
    healthy(again);
  });
}

test('everything works from the keyboard', async () => {
  const page = await open();
  await page.key('Tab');
  assert.equal(await page.run(() => document.activeElement.textContent), 'Edit', 'the first tab stop');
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
  assert.equal(await page.run(() => document.activeElement.textContent), 'Edit');
  healthy(page);
});

test('a draft survives closing the page, and is dropped once the edits are in the report', async () => {
  const file = join(folder, 'draft.html');
  copyFileSync(report, file);
  const page = await open({}, file);
  await page.run(() => { window.ReportBlocks.hide('aside-not-checked-weekends-because-the'); window.ReportBlocks.setText('p-both-options-keep-the-menu', 'The menu stays.'); });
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
  assert.equal(await moved.run(() => document.querySelector('.rb-bar span').textContent), '2 edits, 1 no longer fits this version');
  assert.match(await moved.run(() => window.ReportBlocks.describe()), /made on another version/);
  const done = await reopen(html => html.replace(/<aside>[^]*?<\/aside>/, '').replace('<p>Both options keep the menu as short.', '<p data-block="p-both-options-keep-the-menu">The menu stays.'));
  assert.equal(await done.run(() => window.ReportBlocks.describe().trim()), 'Edits to “Tea shop · Slow mornings”');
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
        await page.run((id, text) => window.ReportBlocks.setText(id, id.startsWith('table') ? `${text.replaceAll('|', '')} | 1` : text), id, text);
        assert.deepEqual(await inspect(page), clean, `${id}: ${text}`);
      }
    }
    // Every paragraph gets one of them, then the file is saved and opened.
    const html = await page.run(attacks => {
      window.ReportBlocks.list().filter(b => b.kind === 'text' && b.text !== null).forEach((b, i) => window.ReportBlocks.setText(b.id, attacks[i % attacks.length] + attacks[(i + 6) % attacks.length]));
      return window.ReportBlocks.html();
    }, ATTACKS);
    const file = join(folder, 'attacked.html');
    writeFileSync(file, html);
    const again = await open({}, file);
    assert.deepEqual(await inspect(again), clean);
    assert.ok(await again.run(() => window.ReportBlocks.html()) === html, 'saving again changes nothing');
    healthy(page);
    healthy(again);
  });

  test('pasted HTML arrives as text', async () => {
    const page = await open();
    await page.hover('p', 'The queue starts at 8:10 and is gone by 9:05.');
    await page.click('.rb-tools button', 'Edit');
    await page.run(() => {
      document.activeElement.select();
      const data = new DataTransfer();
      data.setData('text/html', '<img src=x onerror=alert(1)><b>bold</b>');
      document.activeElement.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
      document.execCommand('insertHTML', false, '<img src=x onerror=alert(1)>');
    });
    await page.click('.rb-editor button', 'Keep');
    assert.deepEqual(await inspect(page), clean);
    healthy(page);
  });

  test('a made-up draft or a made-up saved file cannot smuggle markup or break the page', async () => {
    const page = await open();
    await page.run(() => {
      const key = `report-blocks:${location.pathname}:${document.title}`;
      const bad = [['p-the-queue-starts-at-8', { was: 'The queue starts at 8:10 and is gone by 9:05.', now: '<img src=x onerror=alert(1)>' }], ['__proto__', { hide: true }], ['options', { was: 5, now: {} }], ['table-step-minutes-order-1-kettle', { was: 'x', now: '|' }]];
      localStorage.setItem(key, JSON.stringify({ files: ['[]'], changes: JSON.stringify(bad) }));
    });
    const next = await browser.page({ context: page.context });
    await next.go(pathToFileURL(report).href);
    assert.deepEqual(await inspect(next), clean);
    assert.equal(await shown(next, '<img src=x'), true);
    healthy(next);
    const file = join(folder, 'forged.html');
    writeFileSync(file, readFileSync(report, 'utf8').replace('<p>The queue', '<p data-block="x" data-block-was="<img src=x onerror=alert(1)>">The queue').replace('<table>', '<table data-block-was="no table">'));
    const forged = await open({}, file);
    await forged.click('.rb-bar button', 'Reset');
    assert.deepEqual(await inspect(forged), clean);
    healthy(forged);
  });
});

test('text that editing would damage is only offered for hiding', async () => {
  const page = await open();
  const texts = Object.fromEntries((await page.run(() => window.ReportBlocks.list())).map(b => [b.id, b.text]));
  assert.equal(texts['p-this-line-has-a-styled'], null);
  assert.equal(texts['ul-the-kettle-boils-nine-times'], '- The kettle boils nine times an hour.\n- Each boil fills three pots:\n  - one large\n  - two small\n- Nobody refills it `before` it is empty.');
  assert.equal(texts['ol-buy-a-second-kettle-start'], '1. Buy a second kettle.\n2. Start the first boil at 7:50.');
  // Nested lists, stars and brackets that mean nothing, and glossary rows survive an edit.
  await page.run(() => window.ReportBlocks.setText('ul-the-kettle-boils-nine-times', '- 5 * 3 and [a] stay\n- top\n  1. deep\n    - deeper'));
  assert.equal(await page.run(() => document.querySelector('main > ul').innerHTML), '<li>5 * 3 and [a] stay</li><li>top<ul><li>deep<ul><li>deeper</li></ul></li></ul></li>');
  assert.equal((await block(page, 'ul-the-kettle-boils-nine-times')).text, '- 5 * 3 and [a] stay\n- top\n  - deep\n    - deeper');
  await assert.rejects(page.run(() => window.ReportBlocks.setText('table-step-minutes-order-1-kettle', 'a | b\nc')), /Line 2 has 1 cells, but this table has 2 columns/);
  await assert.rejects(page.run(() => window.ReportBlocks.setText('options', ' ')), /Hide the block instead/);
});

test('without JavaScript the report and a saved copy read normally', async () => {
  const page = await open();
  await page.run(() => window.ReportBlocks.hide('aside-not-checked-weekends-because-the'));
  const file = join(folder, 'no-script.html');
  writeFileSync(file, await page.run(() => window.ReportBlocks.html()));
  const plain = await browser.page();
  await plain.call('Emulation.setScriptExecutionDisabled', { value: true });
  await plain.go(pathToFileURL(file).href);
  assert.equal(await shown(plain, 'The numbers come'), false);
  assert.equal(await shown(plain, 'What we saw'), true);
  assert.equal(await plain.run(() => document.querySelectorAll('.rb-layer').length), 0);
});
