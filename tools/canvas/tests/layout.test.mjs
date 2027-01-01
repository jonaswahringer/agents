/* The layout keeps the contract in layout/widths.mjs, whichever way a diagram runs. */
import assert from 'node:assert/strict';
import { test } from 'bun:test';
import { arrange } from '../layout/diagram.mjs';
import { linkLabelSize, partSize } from '../drawing/shapes.mjs';

const PADDING = { top: 40, left: 16, bottom: 16, right: 16 };
const box = id => ({ id, size: () => ({ width: 100, height: 50 }) });
const frame = (id, width, items) => ({ id, size: () => ({ width, padding: PADDING, words: [[16, width - 16]] }), items });
const arrow = (from, to) => ({ id: `${from}-${to}`, from, to, label: null });

for (const direction of ['right', 'down']) test(`a frame is as wide as its title needs and no taller than what it holds, ${direction}`, async () => {
  for (const { places } of await arrange({ items: [frame('outer', 200, [frame('inner', 400, [box('a')]), box('b')])], arrows: [arrow('a', 'b')] }, direction)) {
    const [outer, inner, a] = ['outer', 'inner', 'a'].map(id => places.get(id));
    assert.ok(inner.width >= 400 && outer.width >= inner.width + 32, `${outer.width} around ${inner.width}`);
    assert.equal(inner.height, PADDING.top + a.height + PADDING.bottom);
    assert.deepEqual([a.x - inner.x, a.y - inner.y], [PADDING.left, PADDING.top], 'places count from the top left of everything');
  }
});

for (const direction of ['right', 'down']) test(`a box that opens makes room and leaves the others as they were, ${direction}`, async () => {
  const graph = items => ({ items, arrows: [arrow('a', 'x'), arrow('x', 'b'), arrow('a', 'c'), arrow('b', 'd')] });
  const closed = graph(['a', 'x', 'b', 'c', 'd'].map(box)), open = graph([box('a'), frame('x', 100, [box('p'), box('q')]), box('b'), box('c'), box('d')]);
  open.arrows[0] = { ...arrow('a', 'p'), continues: 'a-x' };
  open.arrows.push(arrow('p', 'q'));
  const arrangements = await arrange(closed, direction), after = await arrange(open, direction, { graph: closed, arrangements, opened: 'x' });
  assert.deepEqual(after.flatMap(a => a.widths).toSorted(), ['l', 'm', 's'], 'each width once');
  for (const { widths, places, routes } of after) {
    const before = arrangements.find(a => a.widths.includes(widths[0])).places, x = places.get('x');
    for (const id of ['p', 'q']) { const p = places.get(id); assert.ok(p.x >= x.x + 16 && (p.y >= x.y + 40 || p.y >= x.y + 16 && p.x >= x.x + 100 - 16) && p.x + p.width <= x.x + x.width - 16 && p.y + p.height <= x.y + x.height - 16, `${id} is in the box`); }
    for (const [m, n] of [['a', 'b'], ['b', 'c'], ['b', 'd'], ['a', 'd']]) for (const at of ['x', 'y']) {
      const was = before.get(n)[at] - before.get(m)[at], is = places.get(n)[at] - places.get(m)[at];
      assert.ok(Math.sign(Math.round(was)) * Math.sign(Math.round(is)) >= 0, `${m} and ${n} changed sides`);
    }
    const end = routes.get('a-p').points.at(-1), p = places.get('p');
    assert.ok(end.x >= p.x - 1 && end.x <= p.x + p.width + 1 && end.y >= p.y - 1 && end.y <= p.y + p.height + 1, 'the arrow goes on to what is inside');
  }
});

test('an arrow from above does not run through the words of a box that opens', async () => {
  const size = () => ({ width: 200, padding: { ...PADDING, top: 70 }, words: [[12, 180]] }), b = { id: 'b', size: () => ({ width: 200, height: 70 }) };
  const closed = { items: [box('a'), { id: 'x', size: () => ({ width: 200, height: 70 }) }, b], arrows: [arrow('a', 'x'), arrow('a', 'b')] };
  const open = { items: [box('a'), { id: 'x', size, items: [box('p'), box('q')] }, b], arrows: [{ ...arrow('a', 'p'), continues: 'a-x' }, arrow('a', 'b'), arrow('p', 'q')] };
  for (const { places, routes } of await arrange(open, 'down', { graph: closed, arrangements: await arrange(closed, 'down'), opened: 'x' })) {
    const x = places.get('x'), { points } = routes.get('a-p');
    points.slice(1).forEach((p, i) => {
      const from = points[i], upright = Math.abs(from.x - p.x) < 1, top = Math.min(from.y, p.y), bottom = Math.max(from.y, p.y);
      assert.ok(!(upright && p.x > x.x + 12 && p.x < x.x + 180 && top < x.y + 60 && bottom > x.y + 10), `through the title at ${p.x - x.x}`);
    });
  }
});

/* Found among made up diagrams: opening `f0` stretched another box here, or left a slanted line. */
const LEGACY = 'legacy monolith (read only, to be removed in spring)', NIGHTLY = 'nightly reconciliation of every open invoice', ORDERS = 'orders API';
const real = (id, title, note = 'eu-west-1') => ({ id, size: narrow => partSize({ form: 'box', title, note, kind: 'service', sources: [] }, narrow) });
const border = (id, items) => ({ id, size: narrow => partSize({ form: 'frame', title: id }, narrow), items });
const numbered = pairs => pairs.map(([from, to, labelled], i) => ({ id: `a${i}`, from: `b${from}`, to: `b${to}`, label: labelled ? linkLabelSize({ label: 'uses', action: 'uses' }) : null }));
for (const [trouble, direction, items, arrows] of [
  ['a line slanted', 'down', [border('f0', [real('b0', 'b0'), real('b1', ORDERS)]), real('b2', ORDERS), real('b3', NIGHTLY, null), real('b4', LEGACY), real('b5', LEGACY)],
    numbered([[4, 5, true], [2, 3], [1, 5], [2, 3, true], [2, 5, true], [0, 2, true], [0, 5]])],
  ['a box stretched', 'right', [border('f0', [real('b0', LEGACY)]), border('f1', [real('b1', ORDERS), real('b2', ORDERS, null)]), real('b3', ORDERS), real('b4', NIGHTLY), real('b5', LEGACY)],
    numbered([[0, 5, true], [2, 5], [1, 4], [3, 4, true], [0, 5], [0, 5], [2, 4]])],
]) test(`opening a box does not leave ${trouble}`, async () => {
  const inside = new Set(items[0].items.map(i => i.id)), end = id => (inside.has(id) ? 'f0' : id);
  const closed = { items: [real('f0', 'f0', 'x parts'), ...items.slice(1)], arrows: arrows.map(a => ({ ...a, from: end(a.from), to: end(a.to) })).filter(a => a.from !== a.to) };
  for (const { narrow, places, routes } of await arrange({ items, arrows }, direction, { graph: closed, arrangements: await arrange(closed, direction), opened: 'f0' })) {
    for (const item of items.flatMap(i => i.items ?? [i])) { const { width, height } = places.get(item.id), size = item.size(narrow); assert.ok(Math.abs(width - size.width) < 1 && Math.abs(height - size.height) < 1, `${item.id} is ${width} x ${height}`); }
    for (const [id, { points }] of routes) points.slice(1).forEach((p, i) => assert.ok(p.x === points[i].x || p.y === points[i].y, `${id} is slanted`));
  }
});
