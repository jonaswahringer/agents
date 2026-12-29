import { readFileSync, writeFileSync } from 'node:fs';

/** The code in plain ASCII, so that it reads the same in a page of any encoding. */
export const editing = () => readFileSync(new URL('../page/edit.html', import.meta.url), 'utf8').replace(/\r\n?/g, '\n')
  .replace(/[^\0-\x7f]/g, c => `\\u${c.charCodeAt(0).toString(16).padStart(4, '0')}`);

/** Comments, elements that hold text instead of elements, and the end of the body where it is neither. */
const PARTS = /<!--(?:-?>|[^]*?-->)|<(script|style|textarea|title)\b[^>]*>[^]*?<\/\1\s*>|<\/body\s*>/gi;
/** The whole of what `add` puts in, also after a browser has saved it. A page may have comments that look similar. */
const ADDED = /<!-- redline: [^\n]*-->\r?\n<style data-redline(?:="")?>(?:(?!<\/style)[^])*<\/style>\r?\n<script data-redline(?:="")?>(?:(?!<\/script)[^])*<\/script>\r?\n<!-- \/redline -->(?:\r?\n)?/g;

/** The last </body> counts, as in a browser. */
export function beforeBodyEnd(html, extra) {
  const at = [...html.matchAll(PARTS)].findLast(m => /^<\/body/i.test(m[0]))?.index;
  if (at === undefined) return null;
  return html.slice(0, at) + (at && html[at - 1] !== '\n' ? '\n' : '') + extra + html.slice(at);
}

/** Takes editing out of a page again, so that adding it twice changes nothing. */
export function without(html) {
  const page = html.replace(ADDED, '');
  if ([...page.matchAll(PARTS)].some(m => /^<(style|script) data-redline(="")?>/i.test(m[0]))) throw new Error('the redline code in it was changed by hand. Take it out first');
  return page;
}

export function addTo(file) {
  const html = readFileSync(file, 'latin1'); // one character per byte, so that all others stay what they are
  const page = beforeBodyEnd(without(html), editing());
  if (page === null) throw new Error('it has no </body>');
  if (page !== html) writeFileSync(file, page, 'latin1');
}
