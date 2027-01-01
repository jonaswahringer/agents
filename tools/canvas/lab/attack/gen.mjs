/* Nasty but valid canvas texts of 4 to 15 boxes. Seeded. */
import { graphOf, all } from '../graphs.mjs';
import * as shape from '../../kit/shapes.mjs';
const rnd = s => () => { s = (Math.imul(s, 1103515245) + 12345) >>> 0; let t = s ^ s >>> 15; t = Math.imul(t, 2246822519); t ^= t >>> 13; return ((t >>> 0) % 1e6) / 1e6; };
const T = ['api', 'Billing', 'customer portal', 'A', 'nightly reconciliation of every open invoice', 'ETL', 'Kubernetes', 'vector index', 'on-call', 'pdf renderer', 'rate limiter', 'ledger', 'webhooks', 'CRM', 'feature store', 'edge proxy'];
const TL = ['the service that nobody dares to touch since the migration', 'internationalisation_configuration_loader_v2', 'legacy monolith (read only, to be removed in spring)'];
const TC = ['订单服务', '用户数据库', '消息队列', '支付网关与对账中心', '搜索', '日志收集器'];
const LB = ['reads', 'x', 'new orders', 'token', 'on failure', 'every 5 min', 'invoice', 'diff'], LL = ['sends every changed record with its full history', 'asks whether the customer may still do this', 'retries up to five times and then gives up'], LC = ['查询库存', '写入订单记录', '通知', '失败后重新发送'];
const K = ['service', 'api', 'database', 'queue', 'job', 'web', 'agent', 'person', 'cache'], AC = ['asks', 'reads', 'writes', 'sends', 'starts', 'uses'];
export const FEATURES = ['dense', 'back', 'parallel', 'toFrame', 'ownFrame', 'self', 'nested', 'single', 'longText', 'longLabel', 'chinese', 'loners', 'twoGroups', 'choice'];
export function text(seed, only) {
  const r = rnd(seed * 7919 + 17); for (let i = 0; i < 5; i++) r();
  const pick = l => l[Math.floor(r() * l.length)], n = 4 + Math.floor(r() * 12), f = new Set(only ?? FEATURES.filter(() => r() < 0.22));
  const long = f.has('longText'), zh = f.has('chinese');
  const ids = Array.from({ length: n }, (_, i) => `b${i}`), lines = ids.map(id => f.has('choice') && r() < 0.25 ? `${id} = Choice("${pick(['ok?', 'paid already?', 'is it bigger than the limit of the plan?'])}")` : `${id} = Box("${zh && r() < 0.7 ? pick(TC) : long && r() < 0.4 ? pick(TL) : pick(T)}", "${pick(K)}"${r() < 0.35 ? `, "${zh ? '每天凌晨运行' : pick(['Go', 'eu-west-1', 'since 2019, two owners'])}"` : ''})`);
  // frames
  const needFrames = ['toFrame', 'ownFrame', 'nested', 'single'].some(x => f.has(x)) || r() < 0.5, frames = []; const items = [];
  for (let i = 0; i < n;) {
    if (needFrames && r() < 0.45) { const k = Math.min(n - i, f.has('single') && r() < 0.5 ? 1 : 2 + Math.floor(r() * 3)), id = `f${frames.length}`; let inn = ids.slice(i, i + k); frames.push(id);
      const at = lines.length; if (f.has('nested') && k > 1) { const sub = `f${frames.length}`; frames.push(sub); const c = 1 + Math.floor(r() * (k - 1)); lines.push(`${sub} = Frame("${pick(['zone', 'namespace', 'inner group'])}", [${inn.slice(0, c).join(', ')}])`); inn = [sub, ...inn.slice(c)]; }
      lines.push(`${id} = Frame("${long && r() < 0.4 ? 'everything that only runs inside of the private network' : pick(['cluster', 'laptop', 'vendor', 'backend'])}", [${inn.join(', ')}])`); items.push(id); i += k; }
    else items.push(ids[i++]);
  }
  const holds = {}; for (const l of lines) { const m = l.match(/^(f\d+) = Frame\(.*\[(.*)\]\)/); if (m) holds[m[1]] = m[2].split(', '); }
  const deep = id => holds[id] ? holds[id].flatMap(c => [c, ...deep(c)]) : [];
  const arrows = [], lab = () => r() < 0.75 ? `"${zh && r() < 0.6 ? pick(LC) : f.has('longLabel') && r() < 0.5 ? pick(LL) : pick(LB)}"` : 'null', add = (a, b) => arrows.push(`Arrow(${a}, ${b}, ${lab()}, "${pick(AC)}")`);
  const half = f.has('twoGroups') ? n >> 1 : 0, lone = new Set(f.has('loners') ? ids.filter(() => r() < 0.3) : []);
  const ok = (a, b) => !lone.has(ids[a]) && !lone.has(ids[b]) && (!half || (a < half) === (b < half));
  for (let i = 1; i < n; i++) { const a = Math.max(0, i - 1 - Math.floor(r() * 4)); if (ok(a, i)) add(ids[a], ids[i]); }
  const extra = Math.round(n * (f.has('dense') ? 0.9 : 0.25)); for (let i = 0; i < extra; i++) { const a = Math.floor(r() * n), b = Math.floor(r() * n); if (a !== b && ok(a, b)) r() < (f.has('back') ? 0.55 : 0.1) ? add(ids[Math.max(a, b)], ids[Math.min(a, b)]) : add(ids[Math.min(a, b)], ids[Math.max(a, b)]); }
  if (f.has('back')) for (let i = 0; i < 2; i++) { const a = Math.floor(r() * n), b = Math.floor(r() * n); if (a !== b && ok(a, b)) add(ids[Math.max(a, b)], ids[Math.min(a, b)]); }
  if (f.has('parallel')) { const a = Math.floor(r() * (n - 1)), b = Math.min(n - 1, a + 1 + Math.floor(r() * 2)); if (ok(a, b)) for (let i = 0; i < 2 + Math.floor(r() * 2); i++) r() < 0.3 ? add(ids[b], ids[a]) : add(ids[a], ids[b]); }
  if (f.has('self')) add(...Array(2).fill(pick(ids)));
  const everyone = [...ids, ...frames];
  if (f.has('toFrame') && frames.length) for (let i = 0; i < 1 + Math.floor(r() * 2); i++) { const F = pick(frames), o = everyone.filter(e => e !== F && !deep(F).includes(e) && !deep(e).includes(F)); if (o.length) r() < 0.5 ? add(pick(o), F) : add(F, pick(o)); }
  if (f.has('ownFrame') && frames.length) { const F = pick(frames), c = pick(deep(F)); r() < 0.5 ? add(c, F) : add(F, c); }
  const dir = pick(['', '', ', {direction: "right"}', ', {direction: "down"}']);
  return { features: [...f], n, text: `root = Canvas("t", [d])\nd = Diagram([${items.join(', ')}], [${arrows.join(', ')}]${dir})\n${lines.join('\n')}\n` };
}
export const made = seed => { const t = text(seed); return { ...t, graph: graphOf(`seed${seed}`, t.text, 'd') }; };
const swap = (items, id, o) => items.map(i => (i.id === id ? o : i.items ? { ...i, items: swap(i.items, id, o) } : i));
const INNER = [['three', 'root = Canvas("t", [d])\nd = Diagram([x1, x2, x3], [Arrow(x1, x2, "asks", "asks"), Arrow(x2, x3, "writes", "writes")])\nx1 = Box("http", "web")\nx2 = Box("rules", "module", "TypeScript")\nx3 = Box("store", "database")\n'],
  ['five', 'root = Canvas("t", [d])\nd = Diagram([y1, y2, y3, y4, y5], [Arrow(y1, y2, "asks", "asks"), Arrow(y1, y3, "starts", "starts"), Arrow(y2, y4, "reads", "reads"), Arrow(y3, y4, "writes", "writes"), Arrow(y4, y5, "events", "sends"), Arrow(y5, y1, "again", "starts")])\ny1 = Box("router", "module")\ny2 = Box("queries", "module")\ny3 = Box("jobs", "job")\ny4 = Box("tables", "database", "Postgres")\ny5 = Box("outbox", "queue")\n']].map(([n, t]) => graphOf(n, t, 'd'));
/** One box opened with a diagram in it. */
export function openBox(graph, id, which = 0, tag = 'p') {
  const box = all(graph.items).find(i => i.id === id), pre = i => ({ ...i, id: tag + i.id }), inner = INNER[which], node = { typeName: 'Frame', props: { title: box.node.props.title ?? box.node.props.question, items: [] } };
  return { ...graph, items: swap(graph.items, id, { id, node, size: () => shape.frameSize(node.props), items: inner.items.map(pre) }), arrows: [...graph.arrows, ...inner.arrows.map(a => ({ ...a, id: `${tag}-${a.id}`, from: tag + a.from, to: tag + a.to }))] };
}
