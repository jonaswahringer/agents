/* Places a sequence: boxes side by side, and one row for each message. */
const ROW = 46;
const NOTHING = { width: 0, height: 0 };

export function arrangeSequence(graph) {
  const [wide, narrow] = [false, true].map(narrow => place(graph, narrow));
  return narrow.width < wide.width ? [{ ...wide, widths: ['m', 'l'] }, { ...narrow, widths: ['s'] }] : [{ ...wide, widths: ['s', 'm', 'l'] }];
}

function place({ items, arrows }, narrow) {
  const sizes = items.map(item => item.size(narrow)), top = Math.max(...sizes.map(s => s.height)) + 1;
  const indexOf = new Map(items.map((item, i) => [item.id, i]));
  const rows = arrows.map(a => ({ id: a.id, from: indexOf.get(a.from), to: indexOf.get(a.to), size: a.label ?? NOTHING, labelled: Boolean(a.label) }));
  const gaps = sizes.slice(1).map((s, i) => (sizes[i].width + s.width) / 2 + (narrow ? 16 : 28));
  // A label has to fit between the two lines it connects. Short spans first, so that long ones only widen what is still missing.
  const spans = rows.filter(r => r.from !== r.to).map(r => ({ a: Math.min(r.from, r.to), b: Math.max(r.from, r.to), need: r.size.width + 28 })).sort((p, q) => (p.b - p.a) - (q.b - q.a));
  for (const { a, b, need } of spans) {
    const have = gaps.slice(a, b).reduce((sum, g) => sum + g, 0);
    if (have < need) for (let i = a; i < b; i++) gaps[i] += (need - have) / (b - a);
  }
  // A message to itself has its label on the right, where the next line must not cross it.
  for (const r of rows) if (r.from === r.to && r.from < gaps.length) gaps[r.from] = Math.max(gaps[r.from], r.size.width + 48);
  const xs = [sizes[0].width / 2 + 1];
  for (const gap of gaps) xs.push(xs.at(-1) + gap);
  const loops = rows.filter(r => r.from === r.to).map(r => xs[r.from] + 40 + r.size.width);
  return {
    narrow, width: Math.ceil(Math.max(xs.at(-1) + sizes.at(-1).width / 2 + 1, ...loops)), height: top + rows.length * ROW + 24,
    places: new Map(items.map((item, i) => [item.id, { x: xs[i] - sizes[i].width / 2, y: top - sizes[i].height, ...sizes[i] }])),
    routes: new Map(rows.map((row, i) => [row.id, route(row, top + i * ROW + 38, xs)])),
    columns: xs.map(x => ({ x, top })),
  };
}

function route({ from, to, size, labelled }, y, xs) {
  const a = xs[from], b = xs[to];
  if (from !== to) return { points: [{ x: a, y }, { x: b, y }], label: labelled ? { x: (a + b) / 2 - size.width / 2, y: y - 20 } : null };
  return { points: [{ x: a, y: y - 14 }, { x: a + 28, y: y - 14 }, { x: a + 28, y: y + 6 }, { x: a, y: y + 6 }], label: labelled ? { x: a + 36, y: y - 12 } : null };
}
