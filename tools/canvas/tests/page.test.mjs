/* The page in a real browser: exploring diagrams, charts, tables and tabs, by mouse, finger and keyboard. */
import assert from 'node:assert/strict';
import { writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { afterAll, afterEach, beforeAll, describe, setDefaultTimeout, test } from 'bun:test';
import { findBrowser, openBrowser } from '../../../tests/browser.mjs';
import { canvas, local, workspace } from './helpers.mjs';

const SHOTS = process.env.SHOTS; // a folder to leave screenshots in
const EXAMPLES = ['architecture', 'arrows', 'flow', 'dashboard', 'plan', 'words'];
setDefaultTimeout(60000);

describe.skipIf(!findBrowser())('in a browser', () => {
  let space, browser, pages = [];
  beforeAll(async () => {
    space = workspace();
    for (const name of EXAMPLES) assert.equal(canvas('draw', local(`../examples/${name}.canvas`), '-o', join(space.folder, `${name}.html`)).status, 0);
    browser = await openBrowser();
  });
  afterAll(async () => { await browser?.close(); space.remove(); });
  afterEach(() => { for (const page of pages) assert.deepEqual(page.errors, []); pages = []; });

  async function open(name, options) {
    const page = await browser.page(options);
    pages.push(page);
    await page.go(pathToFileURL(join(space.folder, `${name}.html`)).href);
    return page;
  }
  const shot = async (page, name) => { if (SHOTS) writeFileSync(join(SHOTS, `${name}.png`), await page.shot()); };
  const key = (page, key, code = key) => ['keyDown', 'keyUp'].reduce((before, type) => before.then(() => page.call('Input.dispatchKeyEvent', { type, key, code, ...(key === 'Enter' && type === 'keyDown' && { text: '\r' }), windowsVirtualKeyCode: { Enter: 13, Escape: 27, Tab: 9, ArrowRight: 39, ArrowLeft: 37 }[key] })), Promise.resolve());
  /** Labels of what is lit up, and how many parts are. */
  const lit = page => page.run(() => [...document.querySelectorAll('.view:not([hidden]) .tier')].find(s => s.getClientRects().length).querySelectorAll('.arrow.on .label').values().map(t => t.textContent).toArray());
  const detail = page => page.run(() => document.querySelector('.detail:not([hidden])')?.querySelector('h4').textContent ?? null);
  const NODE = (page, title) => page.run(title => { const n = [...document.querySelectorAll('.view:not([hidden]) .node')].find(n => n.getClientRects().length && n.querySelector('.name,.question').textContent === title); n.dataset.test = title; return `[data-test="${title}"]`; }, title);

  for (const width of [360, 390, 728, 1200]) test(`nothing sticks out at ${width} pixels`, async () => {
    for (const name of EXAMPLES) {
      const page = await open(name, { width, height: 900 });
      await shot(page, `${name}-${width}`);
      const { wide, tiers, small } = await page.run(() => ({
        wide: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        tiers: [...document.querySelectorAll('.pan')].filter(p => p.getClientRects().length).map(p => [...p.children].filter(s => s.getClientRects().length).length),
        small: [...document.querySelectorAll('.tier')].filter(s => s.getClientRects().length).map(s => s.getBoundingClientRect().width / s.dataset.width).filter(scale => scale < 0.74),
      }));
      assert.ok(wide <= 0, `${name} is ${wide} pixels too wide`);
      assert.ok(tiers.every(n => n === 1), `${name} shows ${tiers} arrangements`);
      assert.deepEqual(small, [], `${name} has tiny text`);
    }
  });

  // A diagram wider than the window is moved by hand, and starts at its left edge.
  test('everything is centred, however wide the window is', async () => {
    for (const width of [390, 728, 930, 1400]) for (const name of ['architecture', 'flow', 'dashboard', 'plan']) {
      const page = await open(name, { width });
      const off = await page.run(() => ['main', '.view:not([hidden]) .tier', '.view:not([hidden]) h3', '.key'].flatMap(s => [...document.querySelectorAll(s)]).filter(e => e.getClientRects().length && !(e.closest('.pan')?.clientWidth < e.getBoundingClientRect().width)).map(e => {
        const { left, right } = e.getBoundingClientRect();
        return [e.getAttribute('class') ?? e.tagName, Math.round((left + right - document.documentElement.clientWidth) / 2)];
      }).filter(([, by]) => Math.abs(by) > 1));
      assert.deepEqual(off, [], `${name} at ${width}`);
    }
    // The column leaves room on both sides, and a wide diagram uses it.
    const page = await open('flow', { width: 1400 });
    const [column, diagram] = await page.run(() => ['main', '.diagram'].map(s => document.querySelector(s).getBoundingClientRect().width));
    assert.ok(column < 800 && diagram > column + 200, `the column is ${column} wide, the diagram ${diagram}`);
  });
  test('titles and buttons above a diagram are centred row by row, and long ones wrap', async () => {
    const traces = ['Inspect intake', 'Compare previous runs', 'Review delivery status changes'];
    space.file('paths.canvas', `root = Canvas("Paths", [wide, outer])
a = Box("shop", "web")
b = Box("orders", "api")
go = Arrow(a, b, null, "asks")
wide = Diagram([a, b], [go], {traces: [${traces.map(t => `Trace("${t}", [go])`)}]})
outer = Grid([Panel("one", [Grid([small, Text("next to it")])]), Text("next to it")])
small = Diagram([a, b], [go], {title: "DeliveryGatewayCustomerAccountActivityHistoryArchive", traces: [Trace("${traces[2]}", [go])]})`);
    assert.equal(canvas('draw', join(space.folder, 'paths.canvas')).status, 0);
    for (const width of [360, 390, 728, 1400]) {
      const page = await open('paths', { width });
      await shot(page, `paths-${width}`);
      const off = await page.run(() => [...document.querySelectorAll('.diagram')].flatMap(diagram => {
        const frame = diagram.getBoundingClientRect(), rows = new Map();
        for (const e of diagram.querySelectorAll('h3, .chip, .zoom')) {
          // A heading is as wide as its row, so only its text shows whether it fits.
          const text = document.createRange();
          text.selectNodeContents(e);
          const { left, right, top, bottom } = (e.matches('h3') ? text : e).getBoundingClientRect(), row = Math.round((top + bottom) / 2);
          const [l, r] = rows.get(row) ?? [Infinity, -Infinity];
          rows.set(row, [Math.min(l, left), Math.max(r, right)]);
        }
        return [...rows.values()].filter(([l, r]) => l < frame.left - 1 || r > frame.right + 1 || Math.abs(l + r - frame.left - frame.right) > 2).map(([l, r]) => [l - frame.left, frame.right - r]);
      }));
      assert.deepEqual(off, [], `at ${width}`);
    }
  });
  test('no text runs out of its box or over another label', async () => {
    for (const name of ['architecture', 'flow']) for (const width of [360, 728, 1200]) {
      const page = await open(name, { width, height: 900 });
      const found = await page.run(() => {
        const out = [], box = e => e.getBoundingClientRect(), seen = e => e.getClientRects().length > 0;
        for (const node of [...document.querySelectorAll('.node')].filter(seen)) {
          const outer = box(node.querySelector('rect,polygon'));
          for (const t of node.querySelectorAll('text')) { const r = box(t); if (r.left < outer.left + 4 || r.right > outer.right - 4 || r.bottom > outer.bottom) out.push(`box: ${t.textContent}`); }
        }
        for (const svg of [...document.querySelectorAll('.tier')].filter(seen)) {
          for (const line of svg.querySelectorAll('.line')) {
            const ends = line.getAttribute('d').match(/-?[\d.]+,-?[\d.]+/g).map(p => p.split(',').map(Number)), run = (a, b) => Math.hypot(a[0] - b[0], a[1] - b[1]);
            if (Math.min(run(ends[0], ends[1]), run(ends.at(-1), ends.at(-2))) < 10) out.push(`no room for a tip: ${line.parentNode.textContent}`);
          }
          const labels = [...svg.querySelectorAll('.label')], others = [...labels, ...svg.querySelectorAll('.node')];
          for (const a of labels) for (const b of others) {
            const p = box(a), q = box(b);
            if (a !== b && p.left < q.right - 1 && q.left < p.right - 1 && p.top < q.bottom - 3 && q.top < p.bottom - 3) out.push(`label: ${a.textContent} / ${b.textContent.trim().slice(0, 20)}`);
          }
        }
        return out;
      });
      assert.deepEqual(found, [], `${name} at ${width}`);
    }
  });

  test('pointing at a box lights up its connections, leaving dims nothing', async () => {
    const page = await open('architecture');
    await page.hover(await NODE(page, 'claude'));
    assert.deepEqual(await lit(page), ['prompt', 'request']);
    await shot(page, 'hover');
    await page.hover('h1');
    assert.deepEqual(await lit(page), []);
    assert.equal(await page.run(() => document.querySelectorAll('.tier.dim').length), 0);
  });

  test('a click opens the details and keeps the connections, a second one closes them', async () => {
    const page = await open('architecture'), claude = await NODE(page, 'claude');
    await page.click(claude);
    await page.hover('h1');
    assert.equal(await detail(page), 'claude');
    assert.deepEqual(await lit(page), ['prompt', 'request']);
    await shot(page, 'details');
    await page.click(claude);
    assert.equal(await detail(page), null);
    await page.click(claude);
    await page.click('.close');
    assert.equal(await detail(page), null);
  });

  test('details open next to what was clicked, and the page is long enough for them', async () => {
    for (const width of [360, 728, 1200]) {
      const page = await open('architecture', { width, height: 1400 });
      for (const title of ['page', 'redline chat', 'claude', 'Anthropic API']) {
        const box = await NODE(page, title);
        await page.click(box);
        const { gap, sticks, covered } = await page.run(selector => {
          const part = document.querySelector(selector).getBoundingClientRect(), card = document.querySelector('.details.placed').getBoundingClientRect();
          return {
            gap: Math.round(card.left >= part.right ? card.top - part.top : card.top - part.bottom),
            sticks: card.right > document.documentElement.clientWidth || card.bottom + scrollY > document.documentElement.scrollHeight,
            covered: card.left < part.right && card.top < part.bottom,
          };
        }, box);
        assert.ok(gap >= 0 && gap <= 12 && !sticks && !covered, `${title} at ${width}: ${JSON.stringify({ gap, sticks, covered })}`);
        if (title === 'redline chat') await shot(page, `beside-${width}`);
        await key(page, 'Escape');
        if (await detail(page)) await page.click('.close');
      }
    }
  });

  test('a long word in the details wraps inside the card', async () => {
    const word = 'a_very_long_name_'.repeat(12);
    for (const width of [360, 1200]) {
      const page = await open('architecture', { width, height: 1400 });
      await page.click(await NODE(page, 'redline chat')); // the one with a button
      const past = await page.run(word => {
        const detail = document.querySelector('.detail:not([hidden])'), code = document.createElement('code');
        detail.querySelector('p:not(.muted)').append(word);
        code.textContent = word;
        detail.querySelector('p:not(.muted)').append(code);
        detail.querySelector('h4').append(word);
        detail.querySelector('.links li').append(word);
        detail.querySelector('button').append(word);
        const card = document.querySelector('.details.placed');
        return [card.scrollWidth - card.clientWidth, document.documentElement.scrollWidth - document.documentElement.clientWidth];
      }, word);
      assert.deepEqual(past, [0, 0], `at ${width}`);
    }
  });

  test('a click anywhere on an arrow leaves that spot free, so a second one closes the details', async () => {
    const page = await open('architecture', { width: 360, height: 1400 });
    const click = async () => {
      const { x, y } = await page.run(() => {
        const line = [...document.querySelectorAll('.arrow.more .hit')].find(l => l.getClientRects().length), at = line.getPointAtLength(line.getTotalLength() - 14), m = line.getScreenCTM();
        return { x: at.x * m.a + m.e, y: at.y * m.d + m.f };
      });
      for (const type of ['mouseMoved', 'mousePressed', 'mouseReleased']) await page.call('Input.dispatchMouseEvent', { type, x, y, button: 'left', clickCount: 1 });
    };
    await click();
    assert.equal(await detail(page), 'redline chat → claude');
    await click();
    assert.equal(await detail(page), null);
  });

  test('details move with the diagram', async () => {
    const page = await open('architecture', { width: 360, height: 1400 });
    await page.click('[data-zoom="1"]');
    await page.click('[data-zoom="1"]');
    await page.click(await NODE(page, 'page'));
    const look = () => page.run(() => { const c = document.querySelector('.details.placed'); return { top: c.getBoundingClientRect().top, shown: getComputedStyle(c).visibility }; });
    const before = await look();
    const scroll = by => page.run(by => new Promise(done => { const p = document.querySelector('.pan'); p.scrollTop += by; requestAnimationFrame(() => requestAnimationFrame(done)); }), by);
    await scroll(20);
    const after = await look();
    assert.equal(Math.round(before.top - after.top), 20);
    await scroll(5000);
    assert.equal((await look()).shown, 'hidden');
    assert.equal(await page.run(() => document.querySelector('.diagram').style.minHeight), '', 'hidden details leave a gap');
  });

  /** Opens or closes a box, and waits until everything has moved to its place. */
  const turn = async (page, selector) => { await page.click(selector); await page.run(() => Promise.allSettled(document.getAnimations().map(a => a.finished)).then(() => null)); };
  /** Titles of the boxes that are open, and of all that can be seen. */
  const seen = page => page.run(() => { const title = n => [...n.querySelectorAll('.name')].map(t => t.textContent).join(' '), nodes = [...document.querySelectorAll('.node')].filter(n => n.getClientRects().length); return { open: nodes.filter(n => n.matches('.head')).map(title), all: nodes.map(title) }; });
  const PARTS = ['server.mjs', 'conversation.mjs', 'page.mjs', 'decode.mjs'];
  test('a box opens in place: what is around it stays, and it closes again', async () => {
    for (const width of [360, 728, 1200]) {
      const page = await open('architecture', { width }), before = await seen(page);
      await turn(page, '.switch:not([data-shut])');
      await shot(page, `open-${width}`);
      const after = await seen(page);
      assert.deepEqual([after.open, after.all.toSorted()], [['redline chat'], [...before.all, ...PARTS].toSorted()], `at ${width}`);
      const box = await page.run(() => { const [frame, inner] = ['.opened rect', '.node:not(.head)'].map(s => [...document.querySelectorAll(s)].filter(e => e.getClientRects().length).map(e => e.getBoundingClientRect())); return inner.filter(r => r.left > frame[0].left && r.right < frame[0].right && r.top > frame[0].top && r.bottom < frame[0].bottom).length; });
      assert.equal(box, PARTS.length, 'its parts are in it');
      await turn(page, '.switch[data-shut]');
      assert.deepEqual(await seen(page), before);
    }
  });
  test('the details and the keyboard open and close a box too', async () => {
    const page = await open('architecture');
    await page.click(await NODE(page, 'redline chat'));
    assert.equal(await page.run(() => document.querySelector('.detail:not([hidden]) .places').textContent), 'tools/redline/src/server.mjs:10-40');
    const buttons = () => page.run(() => [...document.querySelectorAll('.detail:not([hidden]) [data-go]')].filter(b => b.getClientRects().length).map(b => b.textContent));
    assert.deepEqual(await buttons(), ['open redline chat →']);
    await turn(page, '.detail:not([hidden]) [data-go]');
    assert.deepEqual([await detail(page), (await seen(page)).open], [null, ['redline chat']]);
    await page.click('.head');
    assert.deepEqual(await buttons(), ['close redline chat ×']);
    await key(page, 'Escape');
    assert.equal(await detail(page), null);
    await key(page, 'Escape');
    assert.deepEqual((await seen(page)).open, []);
    await page.run(selector => document.querySelector(selector).focus(), await NODE(page, 'redline chat'));
    await key(page, 'Enter');
    await key(page, 'Enter');
    assert.deepEqual((await seen(page)).open, ['redline chat']);
    assert.equal(await page.run(() => document.activeElement.querySelector('.name')?.textContent), 'redline chat', 'the keyboard stays at the box');
  });
  test('a box in a box opens, another box closes them, and the chosen path and size go along', async () => {
    space.file('deep.canvas', `root = Canvas("Deep", [map])
map = Diagram([user, shop, db], [buys, stores], {traces: [Trace("buy", [buys, stores])]})
user = Box("user", "person")
shop = Box("shop", "service", null, {inside: inner})
db = Box("orders", "database", null, {inside: tables})
buys = Arrow(user, shop, "order", "asks")
stores = Arrow(shop, db, "row", "writes")
inner = Diagram([user, cart, pay, db], [Arrow(user, cart, "order", "asks"), Arrow(cart, pay, null, "asks"), Arrow(pay, db, "row", "writes")])
cart = Box("cart", "module", null, {inside: steps})
pay = Box("pay", "module")
steps = Diagram([check, total], [Arrow(check, total)])
check = Box("check", "step")
total = Box("total", "step")
tables = Diagram([t], [])
t = Box("table", "storage")`);
    assert.equal(canvas('draw', join(space.folder, 'deep.canvas')).status, 0);
    const page = await open('deep');
    const openBox = async title => turn(page, `${await NODE(page, title)} .switch:not([data-shut])`);
    await page.click('.chip', 'buy');
    await page.click('[data-zoom="1"]');
    const size = () => page.run(() => [...document.querySelectorAll('.tier')].filter(s => s.getClientRects().length).map(s => s.getBoundingClientRect().width / s.dataset.width)[0]);
    const zoomed = await size();
    await openBox('shop');
    assert.deepEqual([(await seen(page)).open, (await lit(page)).toSorted(), await size()], [['shop'], ['order', 'row'], zoomed]);
    assert.deepEqual(await page.run(() => [...document.querySelectorAll('.steps:not([hidden]) li')].filter(l => l.getClientRects().length).map(l => l.textContent)), ['user → cart order', 'pay → orders row'], 'the path goes on to the parts');
    await openBox('cart');
    assert.deepEqual((await seen(page)).open, ['shop', 'cart']);
    await shot(page, 'deep');
    await openBox('orders');
    assert.deepEqual((await seen(page)).open, ['orders']);
    await turn(page, '.switch[data-shut]');
    assert.deepEqual((await seen(page)).open, []);
  });

  test('a path shows its steps in order, and each step on its own', async () => {
    const page = await open('architecture');
    await page.click('.chip', 'ask a question');
    await page.hover('h1');
    assert.deepEqual((await lit(page)).toSorted(), ['prompt', 'question', 'reads', 'request']);
    const numbers = await page.run(() => Object.fromEntries([...document.querySelectorAll('.arrow.on')].filter(a => a.getClientRects().length).map(a => [a.querySelector('.label').textContent, a.querySelector('.number text').textContent])));
    assert.deepEqual(numbers, { question: '1', reads: '2', prompt: '3', request: '4' });
    await shot(page, 'path');
    assert.deepEqual(await page.run(() => {
      const box = e => e.getBoundingClientRect(), seen = s => [...document.querySelectorAll(s)].filter(e => e.getClientRects().length), out = [];
      for (const n of seen('.number:not([hidden]) rect')) for (const l of seen('.label, .name, .kind, .arrow polygon')) {
        const p = box(n), q = box(l);
        if (p.left < q.right && q.left < p.right && p.top < q.bottom - 3 && q.top < p.bottom - 3) out.push(l.textContent);
      }
      return out;
    }), [], 'a number covers text or a tip');
    await page.hover('.steps:not([hidden]) li:nth-child(4)');
    assert.deepEqual(await lit(page), ['request']);
    await page.click('.chip', 'ask a question');
    await page.hover('h1');
    assert.deepEqual(await lit(page), []);
  });

  test('works with the keyboard', async () => {
    const page = await open('architecture'), box = await NODE(page, 'claude');
    await key(page, 'Tab'); // so that the browser knows a keyboard is in use
    await page.run(selector => document.querySelector(selector).focus(), box);
    assert.deepEqual(await lit(page), ['prompt', 'request']);
    await key(page, 'Enter');
    assert.equal(await detail(page), 'claude');
    await key(page, 'Escape');
    assert.equal(await detail(page), null);
  });

  test('works with a finger', async () => {
    const page = await open('architecture', { width: 390, height: 800, touch: true });
    await page.click(await NODE(page, 'claude'));
    await page.until(() => document.querySelector('.detail:not([hidden])'));
    assert.equal(await detail(page), 'claude');
    await shot(page, 'phone');
  });

  test('zooms in and back out', async () => {
    const page = await open('architecture', { width: 390, height: 800 });
    const size = () => page.run(() => { const s = [...document.querySelectorAll('.tier')].find(s => s.getClientRects().length), p = s.closest('.pan'); return { svg: Math.round(s.getBoundingClientRect().width), pan: p.clientWidth }; });
    const before = await size();
    await page.click('[data-zoom="1"]');
    await page.click('[data-zoom="1"]');
    const after = await size();
    assert.ok(after.svg > before.svg * 1.3 && after.pan === before.pan, JSON.stringify({ before, after }));
    await page.click('[data-zoom="-1"]');
    while (await page.run(() => !document.querySelector('[data-zoom="-1"]').disabled)) await page.click('[data-zoom="-1"]');
    assert.deepEqual(await size(), before);
  });

  test('a chart names the values under the pointer', async () => {
    const page = await open('dashboard');
    await page.hover('.plot');
    assert.deepEqual(await page.run(() => [...document.querySelectorAll('.tip div')].map(d => d.textContent)), ['Thu', '16.9sall-LLM', '9.4srouted']);
    await shot(page, 'tooltip');
    await page.hover('.bar-track i:last-child');
    assert.match(await page.run(() => document.querySelector('.tip').textContent), /15\.4s.*all-LLM · model/);
    await page.hover('h1');
    assert.ok(await page.run(() => document.querySelector('.tip').hidden));
  });

  test('a table sorts both ways', async () => {
    const page = await open('dashboard');
    const times = () => page.run(() => [...document.querySelectorAll('[data-table] tbody tr')].map(r => r.cells[2].textContent));
    await page.click('[data-table] th button', 'time');
    assert.deepEqual(await times(), ['8.7s', '9.4s', '16.6s', '21.0s']);
    await page.click('[data-table] th button', 'time');
    assert.deepEqual(await times(), ['21.0s', '16.6s', '9.4s', '8.7s']);
  });

  test('tabs switch by click and by arrow key', async () => {
    const page = await open('plan');
    const shown = () => page.run(() => [...document.querySelectorAll('[role=tabpanel]')].map(p => p.getClientRects().length > 0));
    await page.click('[role=tab]', 'options');
    assert.deepEqual(await shown(), [false, true]);
    await shot(page, 'options');
    await key(page, 'ArrowRight');
    assert.deepEqual(await shown(), [true, false]);
  });

  test('takes the colours of T3 Code when it is shown there', async () => {
    const page = await open('architecture');
    assert.ok(!await page.run(() => document.documentElement.classList.contains('embedded')));
    const { folder } = space, { readFileSync } = await import('node:fs');
    writeFileSync(join(folder, 'thread.html'), readFileSync(join(folder, 'architecture.html'), 'utf8').replace('<style>', '<style>:root{--background:rgb(20, 30, 40)}</style><style>'));
    await page.go(pathToFileURL(join(folder, 'thread.html')).href);
    assert.equal(await page.run(() => getComputedStyle(document.documentElement).backgroundColor), 'rgb(20, 30, 40)');
  });
});
