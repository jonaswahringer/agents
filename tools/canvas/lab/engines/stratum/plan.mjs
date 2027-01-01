/* A diagram on its way to an arrangement: boxes, frames and labels as nodes, and arrows as chains of nodes. */

/** Distances in pixels: between two rows, two boxes, a label or a line and its neighbour, two arrows on one side of a box, a line and a box. */
export const SPACE = { rows: 32, boxes: 24, labels: 14, arrows: 14, lines: 10 };
/** Inside a frame: the border, and the border with the title. */
export const PAD = 16, HEAD = 43;
/** From the border of a label's node to its line, and from there to the text. */
const EDGE = 4, BESIDE = 4;

/** Names for the axis the arrows follow and the one across it. */
export const axes = direction => (direction === 'RIGHT'
  ? { along: 'x', across: 'y', long: 'width', wide: 'height', out: 'EAST', in: 'WEST', start: HEAD }
  : { along: 'y', across: 'x', long: 'height', wide: 'width', out: 'SOUTH', in: 'NORTH', start: PAD });

export class Plan {
  /**
   * nodes   kind is box, frame, label or via, a narrow node that keeps a place free for a line. Labels and vias have their `line` at that distance from the side.
   * chains  for every arrow the nodes it passes, in the direction of the diagram; `back` has the arrows that point against it
   * order   for a side of a box the arrows there, if not simply by where they lead; `bare` has frames where a line may run through the title
   */
  constructor({ items, arrows }, narrow, direction) {
    Object.assign(this, { narrow, direction, nodes: new Map(), chains: new Map(), order: new Map(), bare: new Set(), axes: axes(direction) });
    const right = direction === 'RIGHT';
    const add = (list, parentId) => list.forEach(i => {
      const { width, height } = i.size(narrow);
      this.nodes.set(i.id, { id: i.id, rank: this.nodes.size, parentId, kind: i.items ? 'frame' : 'box', tips: i.node.typeName === 'Choice', width, height: i.items ? HEAD : height, ...(i.items && { title: width }) });
      if (i.items) add(i.items, i.id);
    });
    add(items);
    this.back = this.backward(arrows);
    for (const a of arrows) {
      const ends = this.back.has(a.id) ? [a.to, a.from] : [a.from, a.to], loop = a.from === a.to, id = `label ${a.id}`, size = a.label ?? (loop ? { width: 14, height: 14 } : null);
      // The line runs along one side of its label. For a loop that is the side towards the box.
      const beside = right === loop ? { width: BESIDE + EDGE, height: 0 } : { width: 0, height: BESIDE + EDGE };
      if (size) this.nodes.set(id, { id, parentId: this.common(...ends), kind: 'label', loop, width: size.width + beside.width, height: size.height + beside.height, line: right && !loop ? size.height + BESIDE : EDGE });
      this.chains.set(a.id, size ? [ends[0], id, ends[1]] : ends);
    }
    this.link();
  }

  /** What opening a box needs later, as plain data. */
  keep() { return { nodes: [...this.nodes.values()].map(({ ports, ...n }) => n), chains: [...this.chains], back: [...this.back], order: [...this.order], bare: [...this.bare] }; }

  /** The node and the frames around it, from the inside out. */
  above(id) { const list = []; for (; id !== undefined; id = this.nodes.get(id).parentId) list.push(id); return list; }
  /** The innermost frame around both. */
  common(a, b) { const other = this.above(b); return a === b ? this.nodes.get(a).parentId : this.above(a).find(i => other.includes(i)); }
  /** Arrows that run against the ones before them, seen from the frame that holds both ends. They must not turn the diagram around. */
  backward(arrows) {
    const next = new Map(), back = new Set();
    const reaches = (from, to, seen = new Set()) => from === to || (!seen.has(from) && (seen.add(from), (next.get(from) ?? []).some(n => reaches(n, to, seen))));
    for (const { id, from, to } of arrows) {
      const a = this.above(from), b = this.above(to), s = a.findLast(i => !b.includes(i)), t = b.findLast(i => !a.includes(i));
      if (!s || !t) continue;
      if (reaches(t, s)) back.add(id); else next.set(s, [...next.get(s) ?? [], t]);
    }
    return back;
  }
  /** Has to follow every change of chains or nodes. */
  link() {
    this.parts = [...this.chains].flatMap(([arrow, ids]) => ids.slice(1).map((target, i) => ({ id: `${arrow} ${i}`, arrow, source: ids[i], target })));
    this.children = new Map();
    // The ends of arrows that cross the border of each node.
    this.touching = new Map([...this.nodes.keys()].map(id => [id, []]));
    for (const n of this.nodes.values()) this.children.set(n.parentId, [...this.children.get(n.parentId) ?? [], n]);
    for (const p of this.parts) {
      const s = this.above(p.source), t = this.above(p.target);
      p.loop = this.nodes.get(p.target).loop ? 'there' : this.nodes.get(p.source).loop ? 'again' : null;
      // An arrow between a frame and what is in it starts on the inner side of the border.
      p.sides = [t.slice(1).includes(p.source) ? 'in' : 'out', s.slice(1).includes(p.target) || p.loop === 'again' ? 'out' : 'in'];
      if (p.loop === 'again') p.sides[0] = 'in';
      for (const id of s) if (!t.includes(id)) this.touching.get(id).push({ p, end: 0 });
      for (const id of t) if (!s.includes(id)) this.touching.get(id).push({ p, end: 1 });
    }
    return this;
  }
  /** Moves a node with everything in it. */
  move(n, axis, by) { if (!by) return; n[axis] += by; if (n.kind === 'frame') for (const c of this.children.get(n.id) ?? []) this.move(c, axis, by); }
  /** Where a line that goes straight through the node would be. */
  middle(n) { const { across, wide } = this.axes; return n[across] + (n.line ?? n[wide] / 2); }

  /** The least room between two neighbours, and the others in the same row. */
  room(a, b) { return a.line !== undefined || b.line !== undefined ? SPACE.labels : SPACE.boxes; }
  row(n) {
    const { along, long } = this.axes;
    return this.children.get(n.parentId).filter(o => o !== n && o[along] < n[along] + n[long] + 8 && n[along] < o[along] + o[long] + 8);
  }

  /** Moves what is too close together apart. False if the frame has no room for it and may not grow. */
  part(parentId, grow) {
    const { across, wide, start } = this.axes, frame = this.nodes.get(parentId), list = [...this.children.get(parentId)].sort((a, b) => a[across] - b[across]);
    const ends = list.map(n => {
      const low = Math.max(frame ? frame[across] + start : -Infinity, ...this.row(n).filter(o => list.indexOf(o) < list.indexOf(n)).map(o => o[across] + o[wide] + this.room(o, n)));
      this.move(n, across, Math.max(0, low - n[across]));
      return n[across] + n[wide];
    });
    if (!frame) return true;
    const size = Math.max(...ends) + PAD - frame[across];
    if (grow) frame[wide] = Math.max(frame[wide], size);
    return size <= frame[wide] + 1;
  }

  /** Gives every arrow its own place on its box: in the order of the other ends, and straight ahead where it can. */
  spread() {
    const { across, wide } = this.axes, { nodes } = this;
    this.sides = new Map();
    for (const n of nodes.values()) n.ports = [];
    for (const p of this.parts) [p.source, p.target].forEach((id, end) => {
      const n = nodes.get(id), side = p.sides[end], key = `${id} ${side}`, port = { id: `${p.arrow}${end ? '>' : '<'}${id}`, arrow: p.arrow, side: this.axes[side], other: nodes.get(end ? p.source : p.target) };
      p[end ? 'targetPort' : 'sourcePort'] = port.id; p[end ? 't' : 's'] = port;
      n.ports.push(port);
      if (!this.sides.has(key)) this.sides.set(key, []);
      this.sides.get(key).push(port);
    });
    const down = this.direction === 'DOWN', fixed = n => n.line !== undefined || (n.tips && !down);
    for (const [key, list] of this.sides) {
      const n = nodes.get(key.slice(0, key.lastIndexOf(' '))), size = n[wide];
      if (n.loop) { list.forEach((q, i) => { q.offset = i ? size - EDGE : EDGE; }); continue; }
      if (n.line !== undefined) { for (const q of list) q.offset = n.line; continue; }
      const given = this.order.get(key);
      if (given) list.sort((a, b) => given.indexOf(a.id) - given.indexOf(b.id)); else list.sort((a, b) => this.middle(a.other) - this.middle(b.other));
      const space = Math.min(SPACE.arrows, size / (list.length + 1)), edge = Math.min(size / 2, Math.max(space, n.tips && down ? 20 : 12), (size - space * (list.length - 1)) / 2);
      list.forEach((q, i) => {
        const there = this.middle(q.other) - n[across];
        const wish = n.tips && !down ? size * (i + 1) / (list.length + 1) : fixed(q.other) ? there : (there + size / 2) / 2;
        q.offset = Math.max(i ? list[i - 1].offset + space : edge, wish);
      });
      list.reduceRight((limit, q) => (q.offset = Math.min(q.offset, limit)) - space, size - edge);
    }
    return this;
  }

  /** Slides nodes across the arrows, as far as there is room, until lines are straight. */
  settle(rounds, free = () => true) {
    const { along, across, long, wide, start } = this.axes, sorted = [...this.nodes.values()].filter(n => free(n) || n.kind === 'via').sort((a, b) => a[along] - b[along]), turned = [...sorted].reverse();
    for (let round = 0; round < rounds; round++) for (const first of [1, 0]) {
      this.spread();
      for (const n of first ? sorted : turned) {
        const touching = this.touching.get(n.id);
        if (!touching.length) continue;
        const towards = touching.filter(t => t.end === first), wishes = (towards.length ? towards : touching).map(({ p, end }) => {
          const by = this.nodes.get(p.source)[across] + p.s.offset - this.nodes.get(p.target)[across] - p.t.offset;
          return end ? by : -by;
        }).sort((a, b) => a - b);
        let wish = wishes[wishes.length >> 1];
        if (wishes.length % 2 === 0 && Math.abs(wishes[wishes.length / 2 - 1]) <= Math.abs(wish)) wish = wishes[wishes.length / 2 - 1];
        const frame = this.nodes.get(n.parentId);
        let low = frame ? frame[across] + start : -Infinity, high = frame ? frame[across] + frame[wide] - PAD : Infinity;
        for (const o of this.row(n)) if (o[across] < n[across]) low = Math.max(low, o[across] + o[wide] + this.room(o, n)); else high = Math.min(high, o[across] - this.room(n, o));
        this.move(n, across, Math.max(Math.min(0, low - n[across]), Math.min(Math.max(0, high - n[across] - n[wide]), wish)));
      }
    }
    return this;
  }
}
