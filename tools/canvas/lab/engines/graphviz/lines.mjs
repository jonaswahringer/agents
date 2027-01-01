/* Places ranks one after the other and draws the lines between them, with as much room as they need. */
import { tracks } from './channels.mjs';
import { LABEL, LOOP } from './model.mjs';
import { pieces as cut } from './place.mjs';

const TRACK = 18, TIP = 24, PASS = 10; // between two lines, from a line to a box it starts or ends at, from a line to anything else
const QUIET = { box: 40, near: 20 };    // between ranks without bends

export function draw(s) {
  const { nodes, frames, chains, loops, rank, count, down, within } = s;
  const pieces = cut(s).list, gaps = Array.from({ length: count - 1 }, () => []);
  for (const p of pieces) gaps[p.gap].push(p);
  const found = gaps.map(tracks), depth = framePads(s, down ? 40 : 16);

  // Along: one rank after the other.
  const pad = down ? 40 : 16, high = Array(count).fill(0), top = [], bottom = [];
  for (const [id, n] of nodes) high[rank.get(id)] = Math.max(high[rank.get(id)], n.along);
  const onBorder = (r, border) => [...nodes].some(([id, n]) => n.border === border && rank.get(id) === r);
  let at = 0;
  for (let r = 0; r < count; r++) {
    const opening = depth.start[r];
    if (r === 0) top[r] = opening;
    else {
      const gap = gaps[r - 1], { count: n } = found[r - 1], box = id => !nodes.get(id).stop, closed = at + depth.end[r - 1];
      if (n) {
        const first = Math.max(at + (gap.some(p => box(p.from)) ? TIP : PASS), closed + (depth.end[r - 1] ? PASS : 0));
        for (const p of gap) for (const step of p.steps) step.along = first + step.track * TRACK;
        const last = first + (n - 1) * TRACK;
        top[r] = Math.max(last + (gap.some(p => box(p.to)) ? TIP : PASS), last + PASS + opening);
      } else top[r] = Math.max(at + (onBorder(r - 1, 'start') ? pad : onBorder(r, 'end') ? 16 : gap.some(p => box(p.from) && box(p.to)) || !gap.length ? QUIET.box : QUIET.near), closed + opening + (depth.end[r - 1] || opening ? 20 : 0));
    }
    at = bottom[r] = top[r] + high[r];
  }
  const middle = id => (top[rank.get(id)] + bottom[rank.get(id)]) / 2;

  const boxes = new Map(), borders = new Map();
  for (const [id, n] of nodes) if (n.box) boxes.set(id, { across: n.at, along: middle(id) - n.box.along / 2, wide: n.box.across, high: n.box.along });
  for (const id of [...frames.keys()].reverse()) { // inner ones come later, so they are ready first
    const f = frames.get(id), inner = [...nodes].filter(([, n]) => n.frame === id), rects = [...boxes].filter(([b]) => nodes.get(b).frame === id).map(([, b]) => b);
    for (const [other, b] of borders) if (frames.get(other).parent === id) rects.push(b);
    const lines = pieces.filter(p => nodes.get(p.from).frame === id && nodes.get(p.to).frame === id).flatMap(p => p.steps.map(step => step.along));
    const labels = inner.filter(([, n]) => n.label).map(([i, n]) => ({ along: middle(i) - n.along / 2, high: n.along }));
    let first = Math.min(...[...rects, ...labels].map(b => b.along), ...lines) - pad, last = Math.max(...[...rects, ...labels].map(b => b.along + b.high), ...lines) + 16;
    for (const [i, n] of inner) if (n.border === 'start') first = Math.min(first, middle(i)); else if (n.border === 'end') last = Math.max(last, middle(i));
    if (!down) last = Math.max(last, first + f.least);
    borders.set(id, { across: f.start, along: first, wide: f.end - f.start, high: last - first });
  }

  const routes = new Map();
  for (const c of chains) {
    const mine = pieces.filter(p => p.chain === c), points = [];
    for (const p of mine) { let x = p.a; points.push([x]); for (const { to, along } of p.steps) { points.push([x, along], [to, along]); x = to; } points.push([p.b]); }
    points[0][1] = edge(c.from, points[0][0], 1); points.at(-1)[1] = edge(c.to, points.at(-1)[0], -1);
    const corners = points.filter(p => p[1] !== undefined), clean = corners.filter((p, i) => i === 0 || i === corners.length - 1 || Math.abs(p[0] - corners[i - 1][0]) > 0.5 || Math.abs(p[0] - corners[i + 1][0]) > 0.5);
    const stop = c.ids.find(id => nodes.get(id).label), n = nodes.get(stop);
    routes.set(c.arrow.id, { points: c.back ? clean.reverse() : clean, label: stop ? [down ? n.line + LABEL : n.line - LABEL - n.label.across, middle(stop) - n.label.along / 2] : null });
  }
  for (const l of loops) {
    const b = boxes.get(l.box), out = b.across + l.at, m = b.along + b.high / 2, half = Math.min(14, b.high / 2 - 6);
    routes.set(l.arrow.id, { points: [[b.across + b.wide, m - half], [out, m - half], [out, m + half], [b.across + b.wide, m + half]], label: l.label ? [out + LABEL, m - l.label.along / 2] : null });
  }
  /** Where a line leaves (1) or reaches (-1) a box or the border of a frame. The left and right of a choice are tips. */
  function edge(id, x, way) {
    const n = nodes.get(id);
    if (n.border) { const f = borders.get(n.frame); return n.border === 'start' ? f.along : f.along + f.high; }
    const b = boxes.get(id), inset = n.tips && !down ? 16 * Math.abs(x - b.across - b.wide / 2) / (b.wide / 2) : 0;
    return way > 0 ? b.along + b.high - inset : b.along + inset;
  }
  // Dot keeps lines out of other frames on a rank, but not always on the way to the next one.
  const rowsIn = id => { const r = [...nodes].filter(([, n]) => { for (let f = n.frame; f; f = frames.get(f).parent) if (f === id) return true; return false; }).map(([i]) => rank.get(i)); return [Math.min(...r), Math.max(...r)]; };
  const spans = new Map([...frames.keys()].map(id => [id, rowsIn(id)]));
  const through = pieces.filter(p => p.steps.length && [...borders].some(([id, b]) => p.gap >= spans.get(id)[0] && p.gap < spans.get(id)[1] && Math.min(p.a, p.b) < b.across + b.wide && Math.max(p.a, p.b) > b.across
    && ![p.chain.arrow.from, p.chain.arrow.to].some(e => e === id || within(e, id)))).length;
  return { through, ...turned(boxes, borders, routes, chains, loops, down), crossings: found.reduce((sum, f) => sum + f.crossings, 0) };
}

/** How much room the borders of frames need before and after each rank. A border that an arrow touches has a rank of its own, which is the border. */
function framePads({ frames, nodes, rank, count }, pad) {
  const spans = new Map(), side = (i, more) => {
    const list = Array(count).fill(0), needs = new Map([...frames.keys()].map(f => [f, 0]));
    for (const [id, n] of nodes) if (n.frame && !n.border && rank.get(id) === spans.get(n.frame)[i]) needs.set(n.frame, more);
    for (const id of [...frames.keys()].reverse()) {
      const { parent } = frames.get(id), r = spans.get(id)[i];
      if (parent && spans.get(parent)[i] === r) needs.set(parent, Math.max(needs.get(parent), needs.get(id) + more));
      list[r] = Math.max(list[r], needs.get(id));
    }
    return list;
  };
  for (const [id, n] of nodes) for (let f = n.frame; f; f = frames.get(f).parent) { const s = spans.get(f) ?? [Infinity, -1], r = rank.get(id); spans.set(f, [Math.min(s[0], r), Math.max(s[1], r)]); }
  return { start: side(0, pad), end: side(1, 16) };
}

/** From across and along to x and y, starting at the top left of everything. */
function turned(boxes, borders, routes, chains, loops, down) {
  const rect = b => (down ? { x: b.across, y: b.along, width: b.wide, height: b.high } : { x: b.along, y: b.across, width: b.high, height: b.wide }), point = ([a, l]) => (down ? { x: a, y: l } : { x: l, y: a });
  const places = new Map([...borders, ...boxes].map(([id, b]) => [id, rect(b)])), lines = new Map(), labels = new Map([...chains, ...loops].map(c => [c.arrow.id, c.arrow.label]));
  for (const [id, { points, label }] of routes) lines.set(id, { points: points.map(point), label: label && point(label) });
  const all = [...places.values(), ...[...lines].flatMap(([id, { points, label }]) => [...points.map(p => ({ ...p, width: 0, height: 0 })), ...label ? [{ ...label, ...labels.get(id) }] : []])];
  const x = Math.min(...all.map(r => r.x)) - 1, y = Math.min(...all.map(r => r.y)) - 1, move = p => ({ ...p, x: p.x - x, y: p.y - y });
  return {
    width: Math.ceil(Math.max(...all.map(r => r.x + r.width)) - x + 1), height: Math.ceil(Math.max(...all.map(r => r.y + r.height)) - y + 1),
    places: new Map([...places].map(([id, r]) => [id, move(r)])), routes: new Map([...lines].map(([id, l]) => [id, { points: l.points.map(move), label: l.label && move(l.label) }])),
  };
}
