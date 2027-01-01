/* Right-angled lines between boxes that stay where they are, by MSAGL's rectilinear router. */
import { CurveFactory, Edge, FloatingPort, GeomEdge, Node, Point, RectilinearEdgeRouter } from '@msagl/core';

const SEPARATION = 10;
const curve = (l, r, t, b) => CurveFactory.mkRectangleWithRoundedCorners(r - l, b - t, 0, 0, new Point((l + r) / 2, (t + b) / 2));

/** What the router wants to know about an obstacle. MSAGL has a class for it, but doesn't export it. */
class Shape {
  Parents = []; Children = []; Ports = new Set(); IsGroup = false; IsTransparent = false;
  constructor({ l, r, t, b }) { this.BoundaryCurve = curve(l, r, t, b); }
  get BoundingBox() { return this.BoundaryCurve.boundingBox; }
}
/** Keeps the lines as they are: no round corners, and nothing cut off for tips. */
class Router extends RectilinearEdgeRouter { FinaliseEdgeGeometries() {} }

/**
 * obstacles: [{ id, l, r, t, b }], no two of them on top of each other
 * lines: [{ id, from, to }], each end { u, v, of: obstacle or null, l, r }: it may slide between l and r, and its line goes up or down from there
 * bends: what a bend costs, in percent of the way
 * → Map id → [{ u, v }]
 */
export function route(obstacles, lines, bends) {
  const shapes = new Map(obstacles.map(o => [o.id, new Shape(o)]));
  const edges = lines.map(line => {
    const edge = new GeomEdge(new Edge(new Node('a'), new Node('b')));
    [edge.sourcePort, edge.targetPort] = [line.from, line.to].map(({ u, v, of, l, r }, i) => {
      const port = new FloatingPort(null, new Point(u, v));
      if (of === null) return port;
      // A flat box whose edge is at the end of the line: so the line can only leave it up or down.
      port.Curve = i ? curve(Math.min(l, u - 0.1), Math.max(r, u + 0.1), v, v + 1) : curve(Math.min(l, u - 0.1), Math.max(r, u + 0.1), v - 1, v);
      shapes.get(of).Ports.add(port);
      return port;
    });
    return edge;
  });
  const router = new Router(shapes.values(), 1, 0);
  router.edgeSeparatian = SEPARATION / 2; // MSAGL doubles it
  router.BendPenaltyAsAPercentageOfDistance = bends;
  for (const edge of edges) router.AddEdgeGeometryToRoute(edge);
  router.run();
  return new Map(lines.map(({ id }, i) => [id, [...edges[i].curve].map(({ x, y }) => ({ u: x, v: y }))]));
}
