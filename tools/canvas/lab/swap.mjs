/* ENGINE=dagre node --import ./lab/swap.mjs canvas.mjs draw x.canvas     draws with another engine, without changing canvas. */
import { registerHooks } from 'node:module';

const layout = new URL('../src/layout.mjs', import.meta.url).href, engine = new URL(`engines/${process.env.ENGINE}.mjs`, import.meta.url).href;
if (process.env.ENGINE !== 'elk-today') registerHooks({
  resolve(specifier, context, next) {
    const found = next(specifier, context);
    return found.url === layout && context.parentURL?.endsWith('/kit/diagram.mjs') ? { ...found, url: engine } : found;
  },
});
