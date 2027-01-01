/* The layout keeps the contract in layout/widths.mjs, whichever way a diagram runs. */
import assert from 'node:assert/strict';
import { test } from 'bun:test';
import { arrange } from '../layout/diagram.mjs';

const PADDING = { top: 40, left: 16, bottom: 16, right: 16 };
const box = id => ({ id, size: () => ({ width: 100, height: 50 }) });
const frame = (id, width, items) => ({ id, size: () => ({ width }), padding: PADDING, items });
const arrow = (from, to) => ({ id: `${from}-${to}`, from, to, label: null });

for (const direction of ['right', 'down']) test(`a frame is as wide as its title needs and no taller than what it holds, ${direction}`, async () => {
  for (const { places } of await arrange({ items: [frame('outer', 200, [frame('inner', 400, [box('a')]), box('b')])], arrows: [arrow('a', 'b')] }, direction)) {
    const [outer, inner, a] = ['outer', 'inner', 'a'].map(id => places.get(id));
    assert.ok(inner.width >= 400 && outer.width >= inner.width + 32, `${outer.width} around ${inner.width}`);
    assert.equal(inner.height, PADDING.top + a.height + PADDING.bottom);
    assert.deepEqual([a.x - inner.x, a.y - inner.y], [PADDING.left, PADDING.top], 'places count from the top left of everything');
  }
});
