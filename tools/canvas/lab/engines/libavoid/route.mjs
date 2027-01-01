/* Draws all lines with libavoid, around boxes, labels and frames that stay where they are.
   libavoid knows no frames that only some lines may enter. So every frame is routed on its own, from the outside in: outside it is a solid
   box, inside it is a room with four walls, and a line that goes through its border is two lines that meet there. */
import { AvoidLib } from 'libavoid-js';
import { straighten } from '../../common.mjs';
import { all, distance, boxOf, middle, sidesOf } from './geometry.mjs';
import { spread } from './spread.mjs';

await AvoidLib.load();
const avoid = AvoidLib.getInstance(), { RoutingParameter: P, RoutingOption: O, ConnDirFlag: D } = avoid;

/** Distances in pixels, and penalties in pixels of detour. */
export const tune = {
  buffer: 10, nudge: 16, // between lines and boxes (not more: frames have only 16 beside their boxes), and between lines
  bend: 60, crossing: 200, // crossing makes libavoid slow from about 50 boxes on
  shared: 50, // any number above 0 makes lines choose different places on a side; without it libavoid leaves small steps in every second line
  side: 60, wrong: 200, // for an end that is not on the side in the direction of reading, and for one on the opposite side
  more: 5, edge: 8, // places to each side of the middle where a line may start, and how near to a corner
  labelGap: 4, wall: 7, // between a line and a label, and how far outside a frame its walls are
  far: 40, // a line further from its label than this is told where to pass
};

const SIDES = { top: D.ConnDirUp, bottom: D.ConnDirDown, left: D.ConnDirLeft, right: D.ConnDirRight };
const OPPOSITE = { top: 'bottom', bottom: 'top', left: 'right', right: 'left' };

/** skeleton: { places, labels, directions }. Returns a Map from arrow id to points. */
export function route(graph, { places, labels, directions }, direction, back, options) {
  const settings = { ...tune, ...options }, items = all(graph.items), parent = new Map(items.map(i => [i.id, null]));
  for (const f of items) for (const i of f.items ?? []) parent.set(i.id, f.id);
  const frames = [null, ...items.filter(i => i.items).map(i => i.id)], choices = new Set(items.filter(i => i.node?.typeName === 'Choice').map(i => i.id));
  const path = id => (id === null ? [] : [...path(parent.get(id)), id]); // from the outermost frame down to the thing itself
  const pieces = new Map(frames.map(f => [f, []])), lines = new Map();
  for (const a of graph.arrows) {
    if (a.from === a.to) { lines.set(a.id, [loop(places.get(a.to), labels.get(a.id), direction)]); continue; }
    const from = path(a.from), to = path(a.to);
    let n = 0;
    while (n < from.length - 1 && n < to.length - 1 && from[n] === to[n]) n++;
    if (from[n] === to[n]) n++; // one end is a frame around the other: the line stays inside of it
    pieces.get(n ? from[n - 1] : null).push({ a, from: { path: from.slice(n) }, to: { path: to.slice(n) } });
    lines.set(a.id, []);
  }
  for (const frame of frames) {
    const list = pieces.get(frame), drawn = list.length ? routeIn(frame, list, { places, labels, parent, frames, choices, back, settings, direction: directions?.get(frame) ?? direction }) : [];
    list.forEach(({ a, from, to }, i) => {
      lines.get(a.id).push(drawn[i]);
      if (from.path?.length > 1) pieces.get(from.path[0]).push({ a, from: { path: from.path.slice(1) }, to: { port: drawn[i][0] } });
      if (to.path?.length > 1) pieces.get(to.path[0]).push({ a, from: { port: drawn[i].at(-1) }, to: { path: to.path.slice(1) } });
    });
  }
  const result = new Map(graph.arrows.map(a => [a.id, join(lines.get(a.id))]));
  spread(result, items.flatMap(i => (i.items ? sidesOf(places.get(i.id)) : [places.get(i.id)])));
  return result;
}

/** An arrow from a box to itself. libavoid can't draw one: both ends slide to the same point. */
function loop({ x, y, width, height }, label, direction) {
  if (direction === 'DOWN') {
    const right = label?.x > x, side = right ? x + width : x, out = side + (right ? 12 : -12), a = y + height / 3, b = y + height * 2 / 3;
    return [{ x: side, y: a }, { x: out, y: a }, { x: out, y: b }, { x: side, y: b }];
  }
  const below = label?.y > y, side = below ? y + height : y, out = side + (below ? 12 : -12), a = x + width / 3, b = x + width * 2 / 3;
  return [{ x: a, y: side }, { x: a, y: out }, { x: b, y: out }, { x: b, y: side }];
}

/** Puts the parts of a line together, in the order they meet, and takes out points on a straight line. */
function join([first, ...others]) {
  let points = first;
  for (const next of others) points = Math.hypot(next.at(-1).x - points[0].x, next.at(-1).y - points[0].y) < 0.5 ? [...next, ...points.slice(1)] : [...points, ...next.slice(1)];
  return straighten(points).filter((p, i, list) => {
    const a = list[i - 1], b = list[i + 1];
    return !a || !b || !(a.x === p.x && p.x === b.x || a.y === p.y && p.y === b.y);
  });
}

/** Routes what happens directly in one frame, or outside of all. An end is { path } down to a box, or { port }, a point on the border of
    the frame that is settled already. An empty path is the frame itself. */
function routeIn(frame, list, { places, labels, parent, frames, choices, back, settings, direction }) {
  const room = places.get(frame), down = direction === 'DOWN', isHere = p => innermost(p) === frame;
  const innermost = p => frames.reduce((found, f) => { const r = places.get(f); return r && p.x > r.x && p.x < r.x + r.width && p.y > r.y && p.y < r.y + r.height ? f : found; }, null); // outer frames come first
  const router = new avoid.Router(avoid.RouterFlag.OrthogonalRouting);
  try {
    for (const [name, value] of Object.entries({ shapeBufferDistance: settings.buffer, idealNudgingDistance: settings.nudge, segmentPenalty: settings.bend, crossingPenalty: settings.crossing, fixedSharedPathPenalty: settings.shared })) router.setRoutingParameter(P[name], value);
    for (const name of ['nudgeOrthogonalSegmentsConnectedToShapes', 'nudgeSharedPathsWithCommonEndPoint', 'performUnifyingNudgingPreprocessingStep']) router.setRoutingOption(O[name], true);
    const shapes = new Map([...parent].filter(([, above]) => above === frame).map(([id]) => [id, router.addShape(places.get(id))]));
    if (room) {
      const T = 20, x = room.x - settings.wall, y = room.y - settings.wall, width = room.width + 2 * settings.wall, height = room.height + 2 * settings.wall;
      for (const wall of [{ x: x - T, y: y - T, width: width + 2 * T, height: T }, { x: x - T, y: y + height, width: width + 2 * T, height: T }, { x: x - T, y, width: T, height }, { x: x + width, y, width: T, height }]) router.addShape(wall);
    }
    for (const l of labels.values()) if (isHere(middle(l))) { // smaller than it is, as lines may come closer to it than to a box
      const m = middle(l), less = 2 * (settings.buffer - settings.labelGap), width = Math.max(1, l.width - less), height = Math.max(1, l.height - less);
      router.addShape({ x: m.x - width / 2, y: m.y - height / 2, width, height });
    }

    const made = list.map(({ a, from, to }, i) => {
      const label = labels.get(a.id), via = label && isHere(label.via) ? label.via : null;
      const ends = [[from, to], [to, from]].map(([end, other], second) => {
        // Two places at the same point only work in libavoid if they are not quite the same.
        const tiny = (i + 1) * 0.002 + second * 0.001, onwards = (second === 0) !== back.has(a.id), ahead = down ? (onwards ? 'bottom' : 'top') : onwards ? 'right' : 'left';
        if (end.port) return { ...end.port, directions: SIDES[OPPOSITE[sideOf(end.port, room)]] };
        if (!end.path.length) return fromFrame(room, via ?? middle(places.get(other.path.at(-1))), OPPOSITE[ahead], tiny);
        const facing = other.port ? { ...other.port, width: 0, height: 0 } : other.path.length ? places.get(other.path.at(-1)) : null;
        const shape = shapes.get(end.path[0]), box = places.get(end.path[0]), classId = (i + 1) * 2 + second;
        for (const { side, x, y, cost } of spots({ box, target: places.get(end.path.at(-1)), isChoice: choices.has(end.path.at(-1)), facing, via, ahead, settings })) {
          const upright = side === 'top' || side === 'bottom', part = v => Math.max(0, Math.min(1, v));
          const pin = shape.addPin({ classId, x: part((x - box.x + (upright ? tiny : 0)) / box.width), y: part((y - box.y + (upright ? 0 : tiny)) / box.height), directions: SIDES[side] });
          pin.setConnectionCost(cost); pin.setExclusive(false);
        }
        return { shape, pin: classId };
      });
      return { line: router.addConnector(...ends), source: ends[0], label: via && label };
    });
    router.processTransaction();
    const lost = made.filter(({ line, label }) => label && away(line.displayRoute(), label) > settings.far);
    for (const { line, source, label } of lost) { line.setRoutingCheckpoints([label.via]); line.setSource(source); } // checkpoints alone change nothing
    if (lost.length) router.processTransaction();

    return made.map(({ line }, i) => {
      const points = line.displayRoute().map(({ x, y }) => ({ x, y })), { from, to } = list[i];
      if (from.port) slideTo(from.port, points, points[0], points[1]);
      if (to.port) slideTo(to.port, points, points.at(-1), points.at(-2));
      return points;
    });
  } finally { router.delete(); }
}

/** All places where a line may start on a box, or on the frame around it. */
function* spots({ box, target, isChoice, facing, via, ahead, settings }) {
  for (const side of ['top', 'bottom', 'left', 'right']) {
    const upright = side === 'top' || side === 'bottom', [p, size] = upright ? ['x', 'width'] : ['y', 'height'];
    const border = { top: box.y, bottom: box.y + box.height, left: box.x, right: box.x + box.width }[side];
    const cost = side === ahead ? 0 : side === OPPOSITE[ahead] ? settings.wrong : settings.side;
    const spot = (v, more = 0) => ({ side, x: upright ? v : border, y: upright ? border : v, cost: cost + more });
    const center = target[p] + target[size] / 2, edge = isChoice ? 24 : settings.edge, lo = target[p] + edge, hi = target[p] + target[size] - edge;
    yield spot(center);
    if (isChoice && !upright) continue; // a tip
    for (let i = 1; i <= settings.more; i++) for (const v of [center - i * settings.nudge, center + i * settings.nudge]) if (v > lo && v < hi) yield spot(v, i * 0.5);
    // Places from which the line is straight: to where it passes its label, or to the other end.
    if (via && via[p] >= lo && via[p] <= hi) yield spot(via[p]);
    else if (facing) {
      const inset = facing[size] ? settings.edge : 0, from = Math.max(lo, facing[p] + inset), to = Math.min(hi, facing[p] + facing[size] - inset), into = v => Math.max(from, Math.min(to, v));
      if (from <= to) for (const v of new Set([into(center), into(facing[p] + facing[size] / 2), (from + to) / 2])) if (Math.abs(v - center) > 0.5) yield spot(v);
    }
  }
}

/** The end of a line from a frame to something in it. */
function fromFrame(room, towards, side, tiny) {
  const at = side === 'left' || side === 'right' ? { x: side === 'left' ? room.x : room.x + room.width, y: towards.y + tiny } : { x: towards.x + tiny, y: side === 'top' ? room.y : room.y + room.height };
  return { ...at, directions: SIDES[OPPOSITE[side]] };
}

/** The router may have moved an end along the border, but the other part of the line is already there. */
function slideTo(port, points, end, next) {
  const along = Math.abs(end.x - next.x) < 0.01 ? 'x' : 'y', was = end[along];
  for (const p of [end, next]) if (Math.abs(p[along] - was) < 0.01) p[along] = port[along];
}

const sideOf = (p, r) => Object.entries({ top: Math.abs(p.y - r.y), bottom: Math.abs(p.y - r.y - r.height), left: Math.abs(p.x - r.x), right: Math.abs(p.x - r.x - r.width) }).reduce((a, b) => (b[1] < a[1] ? b : a))[0];
const away = (points, l) => Math.min(...points.slice(1).map((p, i) => distance(l, boxOf(points[i], p))));
