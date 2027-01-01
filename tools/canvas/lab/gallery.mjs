/* node gallery.mjs <engine,engine> <graph,graph> [width l|m|s] [out.png]
   Screenshots of the same diagrams for several engines side by side. A pair such as design/model shows closed and open. */
import { mkdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { findBrowser, openBrowser } from '../../../tests/browser.mjs';
import { big, everything, pairs } from './graphs.mjs';
import { page, svg } from './draw.mjs';

const [engines, names, tier = 'l', out] = process.argv.slice(2);
const folder = fileURLToPath(new URL('out/', import.meta.url));
mkdirSync(folder, { recursive: true });
const graphs = [...everything, ...big()];
let body = '';
for (const name of names.split(',')) {
  body += '<div class="lab">';
  for (const engine of engines.split(',')) {
    const { arrange } = await import(`./engines/${engine}.mjs`), at = ls => ls.find(l => l.tiers.includes(tier));
    const pair = pairs.find(p => p.name === name), shown = [];
    if (pair) {
      const before = await arrange(pair.closed, pair.closed.direction);
      shown.push(['closed', pair.closed, before], ['open', pair.open, await arrange(pair.open, pair.open.direction, { layouts: before, opened: pair.id, graph: pair.closed })]);
    } else { const graph = graphs.find(g => g.name === name); shown.push(['', graph, await arrange(graph, graph.direction)]); }
    for (const [what, graph, layouts] of shown) body += `<figure><figcaption>${engine} · ${name} ${what} · ${tier}</figcaption>${svg(graph, at(layouts))}</figure>`;
  }
  body += '</div><hr>';
}
const html = join(folder, `gallery-${process.pid}.html`), png = out ?? join(folder, `${engines}-${names.replaceAll('/', '+')}-${tier}.png`.slice(0, 160));
writeFileSync(html, page('gallery', body));
const browser = await openBrowser(findBrowser());
const tab = await browser.page({ width: 1700, height: 1000, scale: 1 });
await tab.go(pathToFileURL(html).href);
const size = await tab.run(() => ({ width: Math.max(1700, document.documentElement.scrollWidth), height: document.documentElement.scrollHeight }));
await tab.call('Emulation.setDeviceMetricsOverride', { ...size, deviceScaleFactor: 1, mobile: false });
writeFileSync(png, await tab.shot());
await browser.close();
console.log(png, `${size.width}x${size.height}`);
