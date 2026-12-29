/* Just enough HTML to find a tag without taking text, a comment, a script or an attribute's value for one. */
const ATTRIBUTES = String.raw`(?:=\s*"[^"]*"|=\s*'[^']*'|=(?!\s*["'])|[^>=])*`;
const PARTS = new RegExp([
  String.raw`<!--(?:-?>|[^]*?-->)`,
  String.raw`<(script|style|textarea|title|iframe|xmp|noembed|noframes)\b${ATTRIBUTES}>[^]*?</\1\s*>`, // these hold text, not elements
  String.raw`</?[a-z]${ATTRIBUTES}>`,
].join('|'), 'gi');

/** The tags of a page in order, each with its place. Comments are left out, and a script counts as one tag. */
export const tags = html => [...html.matchAll(PARTS)].filter(m => !m[0].startsWith('<!--')).map(m => ({ at: m.index, html: m[0] }));

/** The attributes of a tag, with names in lower case. The first of the same name counts. */
export function attributes(tag) {
  const found = new Map();
  for (const [, name, double, single, bare] of tag.replace(/^<\/?[^\s/>]+/, '').matchAll(/([^\s=/>"']+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+)))?/g)) {
    if (!found.has(name.toLowerCase())) found.set(name.toLowerCase(), double ?? single ?? bare ?? '');
  }
  return found;
}
