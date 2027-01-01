/* Text with **bold**, `code`, [links](https://…), paragraphs and lists. */
import { html } from './html.mjs';

const SPANS = /`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\((https?:\/\/[^\s)]+|mailto:[^\s)]+|#[^\s)]*)\)/g;

/** Text within a line. */
export function inline(text) {
  const parts = [];
  let last = 0;
  for (const m of text.matchAll(SPANS)) {
    parts.push(text.slice(last, m.index), m[1] ? html`<code>${m[1]}</code>` : m[2] ? html`<strong>${m[2]}</strong>` : html`<a href="${m[4]}" target="_blank" rel="noopener">${m[3]}</a>`);
    last = m.index + m[0].length;
  }
  return html`${[...parts, text.slice(last)]}`;
}

/** Paragraphs and lists. */
export function prose(text) {
  return html`${text.trim().split(/\n\s*\n/).map(part => {
    const lines = part.split('\n');
    if (lines.every(l => /^\s*- /.test(l))) return html`<ul>${lines.map(l => html`<li>${inline(l.replace(/^\s*- /, ''))}</li>`)}</ul>`;
    return html`<p>${inline(part)}</p>`;
  })}`;
}
