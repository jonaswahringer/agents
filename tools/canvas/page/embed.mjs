/* A page carries the text it was drawn from, so that it can be changed when the file is long gone. */

/** The text as a part of a page that browsers ignore. Without "<", nothing in it can end that part early. */
export const embed = text => `<script type="application/json" id="canvas-text">${JSON.stringify(text).replaceAll('<', '\\u003c')}</script>`;

/** The text a page was drawn from, or null if it has none that can be read. Other tools may write the tags differently. */
export function extract(page) {
  const found = [...page.matchAll(/<script\b[^>]*\sid\s*=\s*["']?canvas-text(?=["'\s>])[^>]*>([^<]*)<\/script\s*>/gi)].at(-1);
  try {
    const text = JSON.parse(found[1]);
    return typeof text === 'string' ? text : null;
  } catch { return null; }
}
