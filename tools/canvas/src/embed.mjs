/* A page carries the text it was drawn from, so that it can be changed when the file is long gone. */
const OPEN = '<script type="application/json" id="canvas-text">', CLOSE = '</script>';

/** The text as a part of a page that browsers ignore. Without "<", nothing in it can end that part early. */
export const embed = text => OPEN + JSON.stringify(text).replaceAll('<', '\\u003c') + CLOSE;

/** The text a page was drawn from, or null if it has none. */
export function extract(page) {
  const start = page.lastIndexOf(OPEN) + OPEN.length, end = page.indexOf(CLOSE, start);
  if (start < OPEN.length || end < 0) return null;
  return JSON.parse(page.slice(start, end));
}
