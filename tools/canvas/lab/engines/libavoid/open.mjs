/* Opens a box where it is. What is inside comes from the placer; around it everything keeps its place and is only pushed away as far
   as the bigger box needs, level by level: first what is beside it, then the frame around it grows and pushes what is beside that.
   Labels are pushed like boxes, so the room for them and for the lines beside them stays. */
import { cost } from '../../common.mjs';
import { all, extent, middle, nearest } from './geometry.mjs';

const GAP = 28, LANE = 16, LABEL_GAP = 12; // what must stay between boxes, for each line between them, and beside a label
const TRIES = 4;
const moved = (r, x, y) => ({ ...r, x: r.x + x, y: r.y + y, ...(r.via ? { via: { x: r.via.x + x, y: r.via.y + y } } : {}) });
const mapped = (map, f) => new Map([...map].map(([id, r]) => [id, f(r)]));
const AXES = { DOWN: [['y', 'height'], ['x', 'width']], RIGHT: [['x', 'width'], ['y', 'height']] }; // along and across the direction of reading

/** before: an arrangement of the closed diagram. Returns the best skeletons for one width, each { places, labels, directions, price }. */
export async function openInPlace({ graph, before, opened, width, place }) {
  const { direction, narrow } = before, frame = all(graph.items).find(i => i.id === opened), members = new Set(all([frame]).map(i => i.id));
  const inner = graph.arrows.filter(a => members.has(a.from) && members.has(a.to) && !(a.from === opened && a.to === opened)), innerIds = new Set(inner.map(a => a.id));
  const part = ({ places, labels }, direction) => {
    const o = places.get(opened), here = (map, keep) => mapped(new Map([...map].filter(([id]) => keep.has(id))), r => moved(r, -o.x, -o.y));
    return { width: o.width, height: o.height, places: here(places, members), labels: here(labels, innerIds), directions: new Map([...members].map(id => [id, direction])) };
  };
  // Laid out with the whole diagram, it fits its neighbours; alone, it can also go the other way.
  const whole = part(await place(graph, direction, narrow), direction), insides = [whole];
  // Or as in a mirror, for when its neighbours are the other way round. Upside down, frames in it would have no room for their titles.
  if (direction === 'DOWN' || !frame.items.some(i => i.items)) insides.push(mirror(whole, direction));
  for (const d of ['RIGHT', 'DOWN']) insides.push(part(await place({ ...graph, items: [frame], arrows: inner }, d, narrow), d));
  const room = roomIn(graph, before, opened), tries = [];
  for (const inside of insides) for (const anchor of [0.5, 0, 1]) {
    const tried = push(room, inside, AXES[direction], anchor), size = extent([...tried.places.values(), ...tried.labels.values()]);
    tries.push({ ...tried, directions: inside.directions, price: cost({ ...size, narrow }, width) + unrest(before.places, tried.places, opened, members) / 300 + (anchor === 0.5 ? 0 : 0.02) });
  }
  return tries.sort((a, b) => a.price - b.price).slice(0, TRIES);
}

function mirror(inside, direction) {
  const [p, size] = AXES[direction][1], from = direction === 'DOWN' ? inside[size] : inside[size] + 24; // a title is only at the top
  const turn = r => ({ ...r, [p]: from - r[p] - r[size], ...(r.via ? { via: { ...r.via, [p]: from - r.via[p] } } : {}) });
  return { ...inside, places: mapped(inside.places, turn), labels: mapped(inside.labels, turn) };
}

/** How far the others move beyond what the bigger box needs, in pixels on average. */
function unrest(was, now, opened, members) {
  const o = was.get(opened), O = now.get(opened), others = [...was].filter(([id]) => !members.has(id)), past = (v, most) => (v < 0 ? -v : Math.max(0, v - most));
  const far = ([id, r]) => ['x', 'y'].reduce((n, p) => { const size = p === 'x' ? 'width' : 'height'; return n + past(now.get(id)[p] - O[p] - r[p] + o[p], r[p] + r[size] <= o[p] + 1 ? 0 : O[size] - o[size]); }, 0);
  return others.reduce((n, other) => n + far(other), 0) / Math.max(1, others.length);
}

/** The closed diagram as a tree: for every frame, the boxes, frames and labels directly in it. Labels have the key of their arrow after a #. */
function roomIn(graph, { places, routes }, opened) {
  const rects = new Map(places), parent = new Map([...places.keys()].map(id => [id, null])), labelSize = new Map(graph.arrows.map(a => [a.id, a.label]));
  const frames = all(graph.items).filter(i => i.items && places.has(i.id) && i.id !== opened); // outer ones come first
  for (const f of frames) for (const i of f.items) parent.set(i.id, f.id);
  for (const [id, { points, label }] of routes) if (label && labelSize.get(id)) {
    const l = { ...label, ...labelSize.get(id) }, m = middle(l), isIn = r => m.x > r.x && m.x < r.x + r.width && m.y > r.y && m.y < r.y + r.height;
    rects.set(`#${id}`, { ...l, via: nearest(points, l) }); parent.set(`#${id}`, frames.findLast(f => isIn(places.get(f.id)))?.id ?? null);
  }
  const inside = new Map([null, ...rects.keys()].map(id => [id, []]));
  for (const [id, above] of parent) inside.get(above).push(id);
  return { opened, rects, parent, inside, strokes: [...routes.values()].flatMap(({ points }) => points.slice(1).map((p, i) => [points[i], p])) };
}

/** Puts `inside` in the place of the opened box. anchor: how much of what it grows across the direction of reading goes to the left or up. */
function push({ opened, rects, parent, inside: children, strokes }, inside, [[p, size], [q, breadth]], anchor) {
  const now = new Map(rects), shift = (id, axis, by) => now.set(id, moved(now.get(id), axis === 'x' ? by : 0, axis === 'y' ? by : 0));
  const o = rects.get(opened), longer = Math.max(0, inside[size] - o[size]), wider = Math.max(0, inside[breadth] - o[breadth]);
  let grown = { ...o, [size]: o[size] + longer, [breadth]: o[breadth] + wider, [q]: o[q] - wider * anchor };
  for (let id = opened; ; id = parent.get(id)) {
    const was = rects.get(id), around = parent.get(id), others = children.get(around).filter(k => k !== id);
    // Along the direction of reading whole rows move, so that they stay rows.
    for (const k of others) {
      const r = rects.get(k);
      if (r[p] >= was[p] + was[size] - 1) shift(k, p, grown[p] + grown[size] - was[p] - was[size]);
      else if (r[p] + r[size] <= was[p] + 1) shift(k, p, grown[p] - was[p]);
    }
    for (const sign of [1, -1]) makeWay(others, was, grown, sign);
    now.set(id, grown);
    if (around === null) break;
    // The frame around it grows by as much as what is in it.
    const f = rects.get(around), a = extent(children.get(around).map(k => rects.get(k))), b = extent(children.get(around).map(k => now.get(k))), more = v => Math.max(0, v);
    const left = more(a.left - b.left), top = more(a.top - b.top);
    grown = { x: f.x - left, y: f.y - top, width: f.width + left + more(b.left + b.width - a.left - a.width), height: f.height + top + more(b.top + b.height - a.top - a.height) };
  }

  /** To the sides, only what is in the way moves, and what that would run into. All by the same, so that it stays as it was among itself. */
  function makeWay(others, was, grown, sign) {
    const near = r => (sign > 0 ? r[q] : -r[q] - r[breadth]), far = r => (sign > 0 ? r[q] + r[breadth] : -r[q]), level = (a, b) => a[p] < b[p] + b[size] + 4 && b[p] < a[p] + a[size] + 4;
    const side = others.filter(k => near(rects.get(k)) >= far(was) - 1), set = new Set(side.filter(k => level(now.get(k), grown)));
    const gap = k => {
      const lines = strokes.filter(([a, b]) => Math.abs(a[q] - b[q]) < 1 && a[q] * sign > far(was) && a[q] * sign < near(rects.get(k)) && Math.min(a[p], b[p]) < was[p] + was[size] && Math.max(a[p], b[p]) > was[p]).length;
      return Math.min(near(rects.get(k)) - far(was), (k[0] === '#' ? LABEL_GAP : GAP) + LANE * lines);
    };
    const by = Math.max(0, ...[...set].map(k => far(grown) + gap(k) - near(now.get(k))));
    if (!by) return;
    for (const k of set) for (const n of side) { // the set grows while this runs
      const a = now.get(k), b = now.get(n), between = Math.min(GAP, near(rects.get(n)) - far(rects.get(k)));
      if (!set.has(n) && level(a, b) && near(b) >= near(a) && near(b) < far(a) + by + between) set.add(n);
    }
    for (const k of set) shift(k, q, sign * by);
  }

  // What moved takes along what is in it. What is in a frame that grew has moved already.
  const places = new Map(), labels = new Map(), grew = new Set();
  for (let id = opened; id !== null; id = parent.get(id)) grew.add(id);
  (function settle(id, x, y) {
    for (const k of children.get(id)) {
      const r = moved(now.get(k), x, y), was = rects.get(k);
      if (k[0] === '#') labels.set(k.slice(1), r); else places.set(k, r);
      if (grew.has(k)) settle(k, x, y); else settle(k, r.x - was.x, r.y - was.y);
    }
  })(null, 0, 0);
  const f = places.get(opened), x = f.x + (f.width - inside.width) / 2;
  for (const [id, r] of inside.places) if (id !== opened) places.set(id, moved(r, x, f.y));
  for (const [id, r] of inside.labels) labels.set(id, moved(r, x, f.y));
  return { places, labels };
}
