/* Opens a box in an arrangement that exists: its content gets ranks of its own in the same place, and everything else keeps its rank,
   its order and, as far as there is room, its place. */
import { model, ranks, stops } from './model.mjs';
import { authored, crossings, order, pieces, refine } from './place.mjs';

/** old: the closed diagram with everything `place` found out. Returns the same for the open one. */
export function open(old, graph, id, narrow) {
  const box = old.nodes.get(id), row = old.rank.get(id);
  const m = model(graph, old.down, narrow, new Map(old.chains.map(c => [c.arrow.id, c.back])));
  const inside = n => n === id || m.within(n, id) || m.nodes.get(n)?.frame === id;

  // The content gets ranks, close to what it is connected with above and below.
  const mine = new Map([...m.nodes].filter(([n]) => inside(n))), frames = new Map([...m.frames].filter(([f]) => inside(f)).map(([f, v]) => [f, f === id ? { ...v, parent: null } : v]));
  const links = m.chains.filter(c => inside(c.from) || inside(c.to)).map(c => ({ from: inside(c.from) ? c.from : 'above', to: inside(c.to) ? c.to : 'below', label: inside(c.from) && inside(c.to) && c.label }));
  const around = { frame: null }, apart = [...mine.keys()].flatMap(n => [['above', n], [n, 'below']]);
  const inner = ranks({ nodes: new Map([['above', around], ...mine, ['below', around]]), frames, chains: links }, { newrank: true, apart }), deep = Math.max(...[...mine.keys()].map(n => inner.get(n))) - 1;
  const moved = r => (r > row ? r + deep : r), rank = new Map([...m.nodes.keys()].map(n => [n, inside(n) ? row + inner.get(n) - 1 : moved(old.rank.get(n))]));
  const labels = new Map(old.chains.flatMap(c => { const stop = c.ids.find(n => old.nodes.get(n).label); return stop ? [[c.arrow.id, moved(old.rank.get(stop))]] : []; }));

  // Everything outside knows where it was. Arrows that pass the new ranks go straight on there.
  const stay = new Map(), beside = new Map();
  for (const [n, { at, stop }] of old.nodes) if (n !== id && !stop) stay.set(n, at);
  for (const p of pieces(old).list) {
    const at = old.rank.get(p.from), { stop } = old.nodes.get(p.from);
    if (stop) stay.set(`${p.arrow} ${moved(at)}`, old.nodes.get(p.from).at);
    if (at === row && p.from !== id) for (let r = row + 1; r <= row + deep; r++) { stay.set(`${p.arrow} ${r}`, p.a); beside.set(`${p.arrow} ${r}`, stop ? `${p.arrow} ${row}` : p.from); }
  }
  const s = { ...stops(m, rank, { labels, beside, into: id }), tight: old.tight };
  for (const n of stay.keys()) if (!s.nodes.has(n)) stay.delete(n);
  for (const [n, { frame }] of s.nodes) if (!stay.has(n) && frame !== id && !m.within(frame ?? '', id)) stay.set(n, old.frames.get(frame).start + 28); // other frames beside the new ranks

  // The content is ordered by dot, or the other way round if that crosses less with what is there already.
  const between = (known, fresh) => [...known.filter(n => stay.get(n) < box.at), ...fresh, ...known.filter(n => stay.get(n) >= box.at)];
  const found = order(s).map(ids => [ids.filter(n => stay.has(n)).sort((a, b) => stay.get(a) - stay.get(b)), ids.filter(n => !stay.has(n))]);
  const rows = [fresh => fresh, fresh => [...fresh].reverse()].map(turn => authored(s, found.map(([known, fresh]) => between(known, turn(fresh))), stay)).reduce((a, b) => (crossings(s, b) < crossings(s, a) ? b : a));
  return refine(s, rows, stay.set(id, box.at));
}
