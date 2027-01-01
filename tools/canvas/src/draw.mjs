import { readFileSync } from 'node:fs';
import { COMPONENTS } from '../kit/index.mjs';
import { openRepository } from './evidence.mjs';
import { html, markup } from './html.mjs';

const file = path => readFileSync(new URL(path, import.meta.url));
const font = (family, path) => `@font-face{font-family:"${family}";font-weight:100 900;font-display:block;src:url(data:font/woff2;base64,${file(path).toString('base64')}) format("woff2")}`;
const kit = new Map(COMPONENTS.map(c => [c.name, c]));

/** Turns a tree without problems into one HTML file that needs nothing else. */
export async function drawPage(root, { repo }) {
  let ids = 0, excerpts;
  const page = {
    id: () => `c${++ids}`,
    async draw(node) {
      if (Array.isArray(node)) return Promise.all(node.map(page.draw));
      return kit.get(node.typeName).draw(node.props, page, node);
    },
    inline, prose, code,
    excerpt(source) {
      excerpts ??= openRepository(repo);
      const { path, first, code: text, from } = excerpts(source);
      return code(text, { title: path, first, from });
    },
  };
  const body = (await page.draw(root)).text;
  const fonts = font('Canvas Mono', '../vendor/mono.woff2') + (body.includes('class="stat"') ? font('Canvas Sans', '../vendor/sans.woff2') : '');
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="generator" content="canvas">
${html`<title>${root.props.title}</title>`}
<style>${fonts}
${file('../page/theme.css')}
${file('../page/canvas.css')}</style>
<noscript><style>.view[hidden],.detail[hidden],[role=tabpanel][hidden],.steps[hidden]{display:block!important}.zoom,.chips,.close{display:none!important}</style></noscript></head>
<body><main>${body}</main>
<script>${file('../page/canvas.js')}</script></body></html>
`;
}

const SPANS = /`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\((https?:\/\/[^\s)]+|mailto:[^\s)]+|#[^\s)]*)\)/g;

function inline(text) {
  const parts = [];
  let last = 0;
  for (const m of text.matchAll(SPANS)) {
    parts.push(text.slice(last, m.index), m[1] ? html`<code>${m[1]}</code>` : m[2] ? html`<strong>${m[2]}</strong>` : html`<a href="${m[4]}" target="_blank" rel="noopener">${m[3]}</a>`);
    last = m.index + m[0].length;
  }
  return html`${[...parts, text.slice(last)]}`;
}

function prose(text) {
  return html`${text.trim().split(/\n\s*\n/).map(part => {
    const lines = part.split('\n');
    if (lines.every(l => /^\s*- /.test(l))) return html`<ul>${lines.map(l => html`<li>${inline(l.replace(/^\s*- /, ''))}</li>`)}</ul>`;
    return html`<p>${inline(part)}</p>`;
  })}`;
}

function code(text, { title, first, from }) {
  const lines = text.split('\n'), digits = String((first ?? 1) + lines.length - 1).length;
  return html`<figure class="code">${title ? html`<figcaption>${title}${first ? html`<span class="muted">:${first}-${first + lines.length - 1} · ${from}</span>` : ''}</figcaption>` : ''}<pre tabindex="0">${lines.map((l, i) => html`${first ? html`<i>${String(first + i).padStart(digits)}</i>` : ''}${l}${i < lines.length - 1 ? markup('\n') : ''}`)}</pre></figure>`;
}
