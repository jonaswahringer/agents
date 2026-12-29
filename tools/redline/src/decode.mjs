/** The text of an HTML file the way a browser reads it: a byte order mark, then what the page declares, then a guess. */
export function decode(bytes) {
  const mark = [['utf-8', 'efbbbf'], ['utf-16le', 'fffe'], ['utf-16be', 'feff']].find(([, start]) => bytes.toString('hex', 0, 3).startsWith(start));
  const declared = mark?.[0] ?? /<meta\b[^>]*?\bcharset\s*=\s*["']?\s*([\w-]+)/i.exec(bytes.toString('latin1', 0, 4096))?.[1];
  if (!declared) try { return new TextDecoder('utf-8', { fatal: true }).decode(bytes); } catch { return new TextDecoder('windows-1252').decode(bytes); }
  try { return new TextDecoder(declared).decode(bytes); } catch { throw new Error(`Redline can't read the encoding of this page: ${declared}`); }
}
