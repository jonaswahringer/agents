/* Made-up diagrams of any size, always the same for the same number and seed. They look like systems do:
   mostly forwards, some arrows back, some boxes in frames, most arrows labelled. */
const NAMES = ['orders', 'stock', 'users', 'mailer', 'payments', 'search index', 'session cache', 'gateway', 'web shop', 'report builder', 'image resizer', 'audit log', 'feature flags', 'scheduler', 'notification service', 'customer import', 'tax rules', 'price list', 'returns', 'login'];
const KINDS = ['service', 'api', 'database', 'queue', 'job', 'module', 'web', 'storage', 'library', 'agent'];
const NOTES = ['Node.js', 'Postgres', 'runs every night', 'one per customer', 'TypeScript, 3 files', 'outside the cluster'];
const LABELS = ['places order', 'reads', 'new items', 'asks', 'changed rows', 'status', 'retry', 'events', 'checked content', 'token'];
const ACTIONS = ['asks', 'reads', 'writes', 'sends', 'starts', 'uses'];

/** mulberry32 */
const random = seed => () => { seed = seed + 0x6D2B79F5 | 0; let t = Math.imul(seed ^ seed >>> 15, 1 | seed); t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t; return ((t ^ t >>> 14) >>> 0) / 4294967296; };

/** Canvas text of a system with `n` boxes. */
export function system(n, seed = 1) {
  const r = random(n * 1000 + seed), pick = list => list[Math.floor(r() * list.length)];
  const boxes = Array.from({ length: n }, (_, i) => `b${i} = Box("${pick(NAMES)}${n > 20 ? ` ${i}` : ''}", "${pick(KINDS)}"${r() < 0.5 ? `, "${pick(NOTES)}"` : ''})`);
  const pairs = [], has = new Set();
  const add = (a, b) => { if (a !== b && !has.has(`${a} ${b}`)) { has.add(`${a} ${b}`); pairs.push([a, b]); } };
  for (let i = 1; i < n; i++) add(Math.max(0, i - 1 - Math.floor(r() * Math.max(4, i * 0.6))), i);
  for (let i = 0; i < n * 0.3; i++) { const a = Math.floor(r() * (n - 1)), b = Math.min(n - 1, a + 1 + Math.floor(r() * 7)); r() < 0.25 ? add(b, a) : add(a, b); }
  const items = [], frames = [];
  for (let i = 0; i < n;) {
    const size = 2 + Math.floor(r() * 3);
    if (n >= 12 && r() < 0.25 && i + size <= n) { frames.push(`f${frames.length} = Frame("${pick(NAMES)} group", [${Array.from({ length: size }, (_, k) => `b${i + k}`).join(', ')}])`); items.push(`f${frames.length - 1}`); i += size; }
    else items.push(`b${i++}`);
  }
  const arrows = pairs.map(([a, b]) => `Arrow(b${a}, b${b}, ${r() < 0.7 ? `"${pick(LABELS)}"` : 'null'}, "${pick(ACTIONS)}")`);
  return `root = Canvas("${n} boxes", [d])\nd = Diagram([${items.join(', ')}], [${arrows.join(', ')}])\n${[...frames, ...boxes].join('\n')}\n`;
}

/** The diagram behind the first time measurements: every box has two below it, and nearly all also point back at the first. */
export function star(n) {
  const down = Array.from({ length: n - 1 }, (_, i) => `Arrow(b${i + 1 >> 1}, b${i + 1}, "x", "asks")`), back = Array.from({ length: n - 3 }, (_, i) => `Arrow(b${i + 3}, b0, "y", "reads")`);
  return `root = Canvas("T", [d])\nd = Diagram([${Array.from({ length: n }, (_, i) => `b${i}`).join(', ')}], [${[...down, ...back].join(', ')}])\n${Array.from({ length: n }, (_, i) => `b${i} = Box("box ${i}", "service")`).join('\n')}\n`;
}
