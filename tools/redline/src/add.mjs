import { readFileSync, writeFileSync } from 'node:fs';

const START = '<!-- redline: ', END = '<!-- /redline -->\n';
export const editing = () => readFileSync(new URL('../page/edit.html', import.meta.url), 'utf8').replace(/\r\n?/g, '\n');

/** The last </body> counts: the word can also appear in a code sample or a script. */
export function beforeBodyEnd(html, extra) {
  const at = html.toLowerCase().lastIndexOf('</body>');
  if (at < 0) return null;
  return html.slice(0, at) + (at && html[at - 1] !== '\n' ? '\n' : '') + extra + html.slice(at);
}

/** Takes editing out of a page again, so that adding it twice changes nothing. */
export function without(html) {
  const start = html.startsWith(START) ? 0 : html.indexOf(`\n${START}`) + 1;
  if (!start && !html.startsWith(START)) return html;
  const end = html.indexOf(`\n${END}`, start);
  if (end < 0) throw new Error('the redline code in it has no end mark');
  return html.slice(0, start) + html.slice(end + 1 + END.length);
}

export function addTo(file) {
  const html = readFileSync(file, 'utf8');
  const page = beforeBodyEnd(without(html), editing());
  if (page === null) throw new Error('it has no </body>');
  if (page !== html) writeFileSync(file, page);
}
