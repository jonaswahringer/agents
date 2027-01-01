/* The layout keeps the contract in layout/widths.mjs, whichever way a diagram runs. */
import assert from 'node:assert/strict';
import { test } from 'bun:test';
import { arrange } from '../layout/diagram.mjs';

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
    for (const id of ['p', 'q']) { const p = places.get(id); assert.ok(p.x >= x.x + 16 && p.y >= x.y + 40 && p.x + p.width <= x.x + x.width - 16 && p.y + p.height <= x.y + x.height - 16, `${id} is in the box`); }
    for (const [m, n] of [['a', 'b'], ['b', 'c'], ['b', 'd'], ['a', 'd']]) for (const at of ['x', 'y']) {
      const was = before.get(n)[at] - before.get(m)[at], is = places.get(n)[at] - places.get(m)[at];
      assert.ok(Math.sign(Math.round(was)) * Math.sign(Math.round(is)) >= 0, `${m} and ${n} changed sides`);
    }
    const end = routes.get('a-p').points.at(-1), p = places.get('p');
    assert.ok(end.x >= p.x - 1 && end.x <= p.x + p.width + 1 && end.y >= p.y - 1 && end.y <= p.y + p.height + 1, 'the arrow goes on to what is inside');
  }
});
