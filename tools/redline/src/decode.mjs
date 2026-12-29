import { attributes, tags } from './html.mjs';

const MARKS = [['utf-8', 'efbbbf'], ['utf-16le', 'fffe'], ['utf-16be', 'feff']];

/** The text of an HTML file the way a browser reads it: a byte order mark, then what the page declares, then a guess. */
export function decode(bytes) {
  const encoding = MARKS.find(([, start]) => bytes.toString('hex', 0, 3).startsWith(start))?.[0] ?? declared(bytes.toString('latin1'));
  if (!encoding) try { return new TextDecoder('utf-8', { fatal: true }).decode(bytes); } catch { return new TextDecoder('windows-1252').decode(bytes); }
  try { return new TextDecoder(encoding).decode(bytes); } catch { throw new Error(`Redline can't read the encoding of this page: ${encoding}`); }
}

function declared(html) {
  for (const { html: tag } of tags(html)) {
    if (!/^<meta[\s/]/i.test(tag)) continue;
    const meta = attributes(tag);
    const name = meta.get('charset') ?? (/^content-type$/i.test(meta.get('http-equiv') ?? '') ? /charset\s*=\s*["']?\s*([^\s"';]+)/i.exec(meta.get('content') ?? '')?.[1] : undefined);
    if (name) return /^utf-?16/i.test(name.trim()) ? 'utf-8' : name.trim(); // whoever can read the declaration has no UTF-16 before them
  }
}
