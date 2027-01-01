/* One level of a diagram (the whole, or the inside of a frame) in layers, by MSAGL's layered layout.
   It thinks in `u` (across the arrows) and `v` (along them), so that one code serves both directions. */
import { order } from './order.mjs';
import { CurveFactory, Edge, GeomEdge, GeomGraph, GeomLabel, GeomNode, Graph, Label, LayeredLayout, Node, Point, Size, SugiyamaLayoutSettings, layoutGeomGraphInternal } from '@msagl/core';

const BETWEEN = 28, BESIDE = 18, LINES = 12, TRACK = 12, TIP = 14, CORNER = 12;
export const BY = 5; // from a line to its label

/** MSAGL's layered layout with what it leaves out: arrows that start beside each other, frame borders, no gaps for arrows nobody drew. */
class Layers extends LayeredLayout {
  constructor(graph, settings, level) { super(graph, settings, null); this.level = level; }

  /** Ends of arrows on the frame's border belong into the first or the last layer. */
  YLayeringAndOrdering(layering) {
    const { nodes } = this.level;
    return super.YLayeringAndOrdering({ GetLayers: () => {
      const layers = layering.GetLayers(), inner = layers.filter((_, i) => !nodes[i].border), low = Math.min(...inner), high = Math.max(...inner), ends = nodes.some(n => n.border === 'bottom') ? 1 : 0;
      return this.settle(layers.map((l, i) => (nodes[i].border === 'top' ? high - low + ends + 1 : nodes[i].border === 'bottom' ? 0 : l - low + ends)));
    } });
  }
  /** Moves boxes towards the border they have arrows to. MSAGL didn't know yet where that is. */
  settle(layers) {
    const { nodes } = this.level, { edges } = this.gluedDagSkeletonForLayering;
    for (let again = nodes.length, moved = true; again && moved; again--) {
      moved = false;
      for (let i = 0; i < nodes.length; i++) if (!nodes[i].border) {
        const up = edges.filter(e => e.target === i), down = edges.filter(e => e.source === i), pull = up.length - down.length;
        const to = pull > 0 ? Math.min(...up.map(e => layers[e.source])) - 1 : pull < 0 ? Math.max(...down.map(e => layers[e.target])) + 1 : layers[i];
        if (to !== layers[i]) { layers[i] = to; moved = true; }
      }
    }
    return layers;
  }

  /** Starts from MSAGL's order and from the author's, and keeps the better one. */
  YLayeringAndOrderingWithoutHorizontalConstraints(layering) {
    const layers = super.YLayeringAndOrderingWithoutHorizontalConstraints(layering), { nodes } = this.level, links = [];
    for (const { LayerEdges: chain, edge, source, target } of this.database.SkeletonEdges()) chain?.forEach(({ Source, Target }, i) => links.push({
      upper: Source, lower: Target, atUpper: i ? 0.5 : this.along(source, 'bottom', edge.arrow), atLower: i < chain.length - 1 ? 0.5 : this.along(target, 'top', edge.arrow) }));
    const wish = v => (nodes[v]?.border ? undefined : nodes[v] && v), pinned = v => nodes[v]?.key !== undefined;
    const sort = row => (row.every(pinned) ? row.sort((a, b) => nodes[a].key - nodes[b].key) : row);
    const tries = [layers.Layers, layers.Layers.map(row => [...row].sort((a, b) => a - b))].map(rows => { const copy = [...rows].reverse().map(row => sort([...row])); return { cost: order(copy, links, wish, pinned), rows: copy.reverse() }; });
    const best = tries.reduce((a, b) => (b.cost < a.cost ? b : a));
    this.cost = best.cost;
    layers.updateLayers(best.rows);
    return layers;
  }
  /** Where an arrow crosses the border of a box, as a part of its width. */
  along(node, side, arrow) { const n = this.level.nodes[node]; return n[side]?.has(arrow.id) ? n[side].get(arrow.id) / n.u : 0.5; }

  /** Several arrows between the same two boxes: MSAGL sees only the first one until here. */
  InsertVirtualEdgesIfNeeded() {
    for (const list of this.database.RegularMultiedges()) if (list.length > 1) {
      const chain = list[0].LayerEdges, at = e => this.along(e.source, 'bottom', e.edge.arrow) + this.along(e.target, 'top', e.edge.arrow);
      list.sort((a, b) => at(a) - at(b));
      list.forEach((e, i) => { e.LayerEdges = i ? undefined : chain; });
    }
  }
  OptimizeEdgeLabelsLocations() {}
  /** Curves, which we don't want, and they push the labels around. */
  runPostLayering() {}
  /** Pulls lines straight, but to the right it subtracts a label's width where it has to add it, so labels end up on each other. */
  StraightensShortEdges() {}

  CreateXLayoutGraph(layers) {
    const { nodes, labelSide } = this.level, anchors = this.database.Anchors, count = nodes.length, last = new Set();
    this.spread(layers);
    this.sides = new Map();
    for (const e of this.database.AllIntEdges()) if (e.LayerEdges) {
      if (e.LayerEdges.length > 1) last.add(e.LayerEdges.at(-1));
      if (!e.hasLabel) continue;
      const a = anchors[e.LayerEdges[e.LayerEdges.length / 2].Source], side = labelSide(this.shift(e.LayerEdges[0], 'start'), this.shift(e.LayerEdges.at(-1), 'end'));
      this.sides.set(e.edge.arrow.id, side);
      [a.leftAnchor, a.rightAnchor] = side < 0 ? [e.labelWidth + BY, BY] : [BY, e.labelWidth + BY];
    }
    const graph = super.CreateXLayoutGraph(layers);
    let i = 0;
    for (const e of this.properLayeredGraph.Edges) { // super made two edges for each of these, in this order
      const from = this.shift(e, 'start'), to = this.shift(e, 'end'), least = Math.min(from, to);
      for (const s of [from, to]) { graph.edges[i].separation = Math.round(s - least); if (last.has(e)) graph.edges[i].weight++; i++; } // heavier, so that a line bends once, before its end
    }
    for (const e of graph.edges.slice(i)) { const boxes = (e.source < count) + (e.target < count); e.separation -= boxes === 2 ? 0 : boxes ? BETWEEN - BESIDE : BETWEEN - LINES; }
    return graph;
  }
  shift(e, end) { return this.ports.get(e)?.[end] ?? 0; }

  /** Where each arrow leaves and enters its box, from the middle of the box, in the order of the other ends. */
  spread(layers) {
    this.ports = new Map();
    const ends = new Map(), add = (key, e, end, to, arrow) => ends.set(key, [...ends.get(key) ?? [], { e, end, at: layers.x[to], arrow }]);
    for (const { LayerEdges: chain, source, target, edge } of this.database.AllIntEdges()) if (chain) {
      add(`${source} bottom`, chain[0], 'start', chain[0].Target, edge.arrow);
      add(`${target} top`, chain.at(-1), 'end', chain.at(-1).Source, edge.arrow);
    }
    this.rims = [...ends].map(([key, list]) => {
      const [index, side] = key.split(' '), node = this.level.nodes[index], middle = -(node.loop ?? 0) / 2, half = Math.max(0, (node.u - (node.loop ?? 0)) / 2 - CORNER), step = Math.min(LINES + 4, 2 * half / Math.max(1, list.length - 1));
      list.sort((a, b) => a.at - b.at);
      list.forEach(({ e, end, arrow }, i) => {
        const fixed = node[side]?.get(arrow.id);
        this.ports.set(e, { ...this.ports.get(e), [end]: fixed === undefined ? middle + (i - (list.length - 1) / 2) * step : fixed - node.u / 2 });
      });
      return { ends: list.map(({ e, end, arrow }) => ({ e, end, free: node[side]?.get(arrow.id) === undefined })), at: +index, low: middle - half, high: middle + half };
    });
  }

  /** Slides ends along their boxes when that makes a line straight. */
  slide() {
    const { Anchors: anchors } = this.database;
    for (let round = 0; round < 2; round++) for (const { ends, at, low, high } of this.rims) ends.forEach(({ e, end, free }, i) => {
      const other = end === 'start' ? 'end' : 'start', wanted = anchors[end === 'start' ? e.Target : e.Source].x + this.shift(e, other) - anchors[at].x, port = this.ports.get(e);
      const l = i ? this.shift(ends[i - 1].e, end) + LINES : low, r = i < ends.length - 1 ? this.shift(ends[i + 1].e, end) - LINES : high;
      if (free && wanted >= Math.max(l, low) && wanted <= Math.min(r, high)) port[end] = wanted;
    });
  }
}

/**
 * nodes: [{ id, u, v, loop?: how much of `u` is for an arrow to itself, border?: 'top' | 'bottom', top?, bottom?: Map arrow → u from its left edge where it has to end }]
 * arrows: [{ id, from, to, label: { u, v } | null }], none of them backwards
 * labelSide: where the arrow starts and ends, from the middle of its boxes → -1 or 1, the side of the line for its label
 * → { u, v, nodes: Map id → { u, v } (top left), labels: Map arrow → { u, v, side, size } (u of the line, and how far the label reaches from it), ports: Map arrow → { start, end, next, previous } (next and previous: its first and last stop on the way), stops: [u] of everything }
 */
export function layers(nodes, arrows, labelSide) {
  const graph = new GeomGraph(new Graph('level')), byId = new Map();
  for (const n of nodes) {
    const node = new Node(n.id); graph.graph.addNode(node); byId.set(n.id, node);
    GeomNode.mkNode(CurveFactory.mkRectangleWithRoundedCorners(n.u, Math.max(1, n.v), 0, 0, new Point(0, 0)), node);
  }
  for (const a of arrows) {
    const edge = new Edge(byId.get(a.from), byId.get(a.to)), geom = new GeomEdge(edge);
    geom.arrow = a;
    if (a.label) { edge.label = new Label(edge); new GeomLabel(edge.label, new Size(a.label.u, a.label.v)); }
  }
  const settings = new SugiyamaLayoutSettings();
  Object.assign(settings, { MinNodeWidth: 1, MinNodeHeight: 1, NodeSeparation: BETWEEN });
  const layout = new Layers(graph, settings, { nodes, labelSide });
  layout.run();
  layout.slide();

  const anchors = layout.database.Anchors, n = nodes.length, labels = new Map(), at = { nodes: new Map(), labels: new Map(), ports: new Map() };
  for (const e of layout.database.AllIntEdges()) if (e.hasLabel) labels.set(e.LayerEdges[e.LayerEdges.length / 2].Source, e.edge.arrow);
  const empty = i => i >= n && !labels.has(i), rows = [...layout.engineLayerArrays.Layers].reverse().filter(row => !row.every(empty)), height = i => (i < n ? nodes[i].v : labels.get(i)?.label.v ?? 0);
  const out = i => [...layout.properLayeredGraph.OutEdges(i)], kept = new Set(rows.flat());
  const follow = e => { let to = e; while (!kept.has(to.Target)) [to] = out(to.Target); return [anchors[e.Source].x + layout.shift(e, 'start'), anchors[to.Target].x + layout.shift(to, 'end')]; };
  let v = 0;
  rows.forEach((row, r) => {
    const tall = Math.max(...row.map(height));
    for (const i of row) {
      const top = v + (tall - height(i)) / 2;
      if (i < n) at.nodes.set(nodes[i].id, { u: anchors[i].x - nodes[i].u / 2, v: top });
      else if (labels.has(i)) at.labels.set(labels.get(i).id, { u: anchors[i].x, v: top, side: layout.sides.get(labels.get(i).id), size: labels.get(i).label.u + BY });
    }
    v += tall + (r < rows.length - 1 ? gap(row.flatMap(out).map(follow)) : 0);
  });
  for (const e of layout.database.AllIntEdges()) if (e.LayerEdges) {
    const first = e.LayerEdges[0], last = e.LayerEdges.at(-1);
    at.ports.set(e.edge.arrow.id, { start: anchors[e.source].x + layout.shift(first, 'start'), end: anchors[e.target].x + layout.shift(last, 'end'), next: anchors[first.Target].x, previous: anchors[last.Source].x });
  }
  return { ...at, cost: layout.cost, stops: anchors.map(a => a.x), v };
}

/** Room between two layers: as many tracks as there are lines that go sideways next to each other. */
export function gap(lines) {
  const spans = lines.map(([a, b]) => [Math.min(a, b), Math.max(a, b)]).filter(([a, b]) => b - a > 1);
  const tracks = Math.max(0, ...spans.map(([x]) => spans.filter(([a, b]) => a <= x && x < b).length));
  return 2 * TIP + Math.max(0, tracks - 1) * TRACK;
}

/** MSAGL breaks ties with its own random numbers. This sets them back, so that the same diagram always looks the same. */
export function startOver() {
  const graph = new GeomGraph(new Graph('nothing')), node = new Node('nothing'), nothing = () => {};
  graph.graph.addNode(node);
  GeomNode.mkNode(CurveFactory.mkRectangleWithRoundedCorners(1, 1, 0, 0, new Point(0, 0)), node);
  layoutGeomGraphInternal(graph, null, nothing, nothing, nothing, 1);
}
