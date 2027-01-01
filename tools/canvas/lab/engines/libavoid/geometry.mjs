/** The point of a line that is nearest to the middle of a label. */
export function nearest(points, { x, y, width, height }) {
  const c = { x: x + width / 2, y: y + height / 2 }, clamp = (v, p, q) => Math.max(Math.min(p, q), Math.min(Math.max(p, q), v));
  let best, least = Infinity;
  for (let i = 1; i < points.length; i++) {
    const a = points[i - 1], b = points[i], p = { x: clamp(c.x, a.x, b.x), y: clamp(c.y, a.y, b.y) }, d = Math.hypot(p.x - c.x, p.y - c.y);
    if (d < least) { least = d; best = p; }
  }
  return best;
}
export const boxOf = (p, q) => ({ x: Math.min(p.x, q.x), y: Math.min(p.y, q.y), width: Math.abs(p.x - q.x), height: Math.abs(p.y - q.y) });
/** Two rectangles overlap, or are less than `more` apart. */
export const hits = (a, b, more = 0) => a.x < b.x + b.width + more && b.x < a.x + a.width + more && a.y < b.y + b.height + more && b.y < a.y + a.height + more;
/** The four sides of a rectangle. */
export const sidesOf = ({ x, y, width, height }) => [{ x, y, width, height: 0 }, { x, y: y + height, width, height: 0 }, { x, y, width: 0, height }, { x: x + width, y, width: 0, height }];
export const all = items => items.flatMap(i => [i, ...(i.items ? all(i.items) : [])]);
export const middle = r => ({ x: r.x + r.width / 2, y: r.y + r.height / 2 });
export const distance = (a, b) => Math.hypot(Math.max(0, a.x - b.x - b.width, b.x - a.x - a.width), Math.max(0, a.y - b.y - b.height, b.y - a.y - a.height));
/** How much room there is around some rectangles and points. */
export function extent(rects) {
  const left = Math.min(...rects.map(r => r.x)), top = Math.min(...rects.map(r => r.y));
  return { left, top, width: Math.max(...rects.map(r => r.x + (r.width ?? 0))) - left, height: Math.max(...rects.map(r => r.y + (r.height ?? 0))) - top };
}
