/* When a passage is too narrow for all its lines, libavoid leaves some of them on top of each other (seen from about 20 boxes on).
   This moves one of two such parts to the side, if there is room. */
import { boxOf, hits } from './geometry.mjs';

/** walls: rectangles no line may touch: boxes, and the four sides of every frame. Changes `lines`. */
export function spread(lines, walls) {
  const list = [...lines.values()], upright = s => s.width < 0.6;
  for (const line of list) for (let i = 1; i < line.length - 2; i++) {
    const [a, b] = [line[i], line[i + 1]], now = boxOf(a, b), axis = upright(now) ? 'x' : 'y', others = list.filter(l => l !== line).flatMap(l => l.slice(1).map((p, k) => boxOf(l[k], p))).filter(s => upright(s) === upright(now));
    const close = (s, room) => others.some(o => { const near = Math.abs(o[axis] - s[axis]) < room, [p, size] = axis === 'x' ? ['y', 'height'] : ['x', 'width']; return near && Math.min(o[p] + o[size], s[p] + s[size]) - Math.max(o[p], s[p]) > 8; });
    if (!close(now, 4)) continue;
    for (const by of [14, -14, 10, -10, 7, -7, 5, -5]) {
      const moved = { ...now, [axis]: now[axis] + by }, swept = boxOf({ x: Math.min(now.x, moved.x), y: Math.min(now.y, moved.y) }, { x: Math.max(now.x + now.width, moved.x + moved.width), y: Math.max(now.y + now.height, moved.y + moved.height) });
      // The first and the last part of a line must stay long enough for a tip.
      const short = (i === 1 && Math.abs(line[0][axis] - moved[axis]) < 10) || (i === line.length - 3 && Math.abs(line.at(-1)[axis] - moved[axis]) < 10);
      if (short || close(moved, Math.abs(by) < 7 ? 4 : 6) || walls.some(w => hits(swept, w, 3) && !hits(now, w, 3))) continue;
      a[axis] += by; b[axis] += by;
      break;
    }
  }
}
