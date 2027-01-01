import { readFileSync } from 'node:fs';
import { html } from '../drawing/html.mjs';
import { COMPONENTS } from '../kit/index.mjs';
import { embed } from './embed.mjs';

const file = path => readFileSync(new URL(path, import.meta.url));
const font = (family, path) => `@font-face{font-family:"${family}";font-weight:100 900;font-display:block;src:url(data:font/woff2;base64,${file(path).toString('base64')}) format("woff2")}`;
const kit = new Map(COMPONENTS.map(c => [c.name, c]));

/** Turns a tree without problems into one HTML file that needs nothing else. `text` is what the page carries to be drawn again, and `open` the title of a box that is open at first. */
export async function drawPage(root, { find, text, open }) {
  let ids = 0;
  const boxes = new Set();
  /** What every component gets to draw itself with. */
  const page = {
    id: () => `c${++ids}`,
    async draw(node) {
      if (Array.isArray(node)) return Promise.all(node.map(page.draw));
      return kit.get(node.typeName).draw(node.props, page, node);
    },
    find,
    opens: title => { boxes.add(title); return title === open; },
  };
  const body = (await page.draw(root)).text;
  if (open && !boxes.has(open)) throw new Error(`No box "${open}" can be opened${boxes.size ? `. These can: ${[...boxes].join(', ')}` : ''}`);
  const fonts = font('Canvas Mono', '../vendor/mono.woff2') + (body.includes('class="stat"') ? font('Canvas Sans', '../vendor/sans.woff2') : '');
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="generator" content="canvas">
${html`<title>${root.props.title}</title>`}
<style>${fonts}
${file('theme.css')}
${file('canvas.css')}</style>
<noscript><style>.view[hidden],.detail[hidden],[role=tabpanel][hidden],.steps[hidden]{display:block!important}.zoom,.chips,.close,[data-go]{display:none!important}</style></noscript></head>
<body><main>${body}</main>
${embed(text)}
<script>${file('canvas.js')}</script></body></html>
`;
}
