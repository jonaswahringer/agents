/* Draws arrangements with the shapes and the look of canvas, for every engine alike. */
import { readFileSync } from 'node:fs';
import * as shape from '../kit/shapes.mjs';
import { html, markup } from '../src/html.mjs';
import { all } from './graphs.mjs';

const file = path => readFileSync(new URL(path, import.meta.url));
const DRAW = { Box: shape.drawBox, Choice: shape.drawChoice, Frame: shape.drawFrame };

/** One arrangement as an SVG, the way kit/diagram.mjs puts it together. */
export function svg(graph, l) {
  const items = all(graph.items);
  return html`<svg class="tier" viewBox="0 0 ${l.width} ${l.height}" style="width:${l.width}px;height:${l.height}px;max-width:none" role="group" aria-label="${graph.name}">
${items.filter(e => e.items).map(e => shape.drawFrame(e.node.props, l.places.get(e.id), e.id))}
${graph.arrows.map(a => { const r = l.routes.get(a.id); return shape.drawArrow({ text: a.text, action: a.action, more: false }, r.points, r.label, a); })}
${items.filter(e => e.items).map(e => shape.drawFrameTitle(e.node.props, l.places.get(e.id)))}
${items.filter(e => !e.items).map(e => DRAW[e.node.typeName](e.node.props, l.places.get(e.id), e.id, l.narrow))}</svg>`.text;
}

export const page = (title, body, extra = '') => `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>${title}</title><style>
@font-face{font-family:"Canvas Mono";font-weight:100 900;src:url(data:font/woff2;base64,${file('../vendor/mono.woff2').toString('base64')}) format("woff2")}
${file('../page/theme.css')}
${file('../page/canvas.css')}
body{margin:16px;max-width:none}main{max-width:none}.lab svg.tier{display:block;width:auto;height:auto;margin:0}.lab{display:flex;flex-wrap:wrap;gap:28px;align-items:flex-start;justify-content:center}.lab figure{margin:0}.lab figcaption{font:13px var(--mono,monospace);margin:0 0 8px}${extra}</style></head><body>${body}</body></html>`;
export { html, markup };
