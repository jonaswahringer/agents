/* What a diagram is about: parts, the links between them, and the paths through them.
   Nothing here knows how any of it looks or where it goes.

   system  { id, title, direction, parts, links, paths, opener }    opener: { system, part } that it opens from, or null
   part    { id, form: box | choice | frame, title, kind, type, note, mark, outside, text, sources, parts, inside }
           parts: what a frame holds    inside: the system that opens, or null
   link    { id, from, to, label, action, dashed, text, sources }   from and to are parts
   path    { title, steps }                                         steps are links

   A box opens in place, so what is inside it can point at what stands around it. A scene is what the reader sees then:
   the outermost system, in which a system and everything that it opens from is open. */

const FORMS = { Box: 'box', Choice: 'choice', Frame: 'frame' };
const list = value => [value ?? []].flat();

/** What an arrow points at when it says so in quotes: a name, or else a title that only one of them has. */
export function pointedAt(word, things) {
  const titled = [...things.values()].filter(t => t.title === word);
  return things.get(word) ?? (titled.length === 1 ? titled[0] : undefined);
}

/** From what an agent wrote in a Diagram. `newId` gives every part and link a name that is unique on the page. */
export const systemOf = (props, newId) => build(props, newId, null);

/** From a Sequence. Its boxes are only names at the top, so there is nothing to open. */
export function conversationOf({ parts, messages, title }, newId) {
  const known = new Map(parts.map(node => [node.statementId, { ...partOf(node, newId()), text: undefined, sources: [] }]));
  return {
    id: newId(), title, opener: null, parts: [...known.values()], paths: [],
    links: messages.map(({ props }) => ({ id: newId(), from: known.get(props.from.statementId), to: known.get(props.to.statementId), label: props.label, dashed: Boolean(props.more?.reply), sources: [] })),
  };
}

/** Every part of a system, each frame before what it holds. */
export const partsIn = ({ parts }) => parts.flatMap(part => [part, ...partsIn(part)]);

/** A system and all that open from it. */
export const systemsIn = system => [system, ...partsIn(system).flatMap(part => (part.inside ? systemsIn(part.inside) : []))];

/** What shows when `system` is open. Like a system, and its open parts are `open` and hold what is inside them. */
export function sceneOf(system) {
  const chain = [];
  for (let s = system; s; s = s.opener?.system) chain.unshift(s);
  const opened = new Map(chain.slice(1).map(s => [s.opener.part, s])), goesOn = new Map();
  const nest = parts => parts.map(part => ({ ...part, open: opened.has(part), parts: nest(opened.get(part)?.parts ?? part.parts) }));
  const links = chain.slice(1).reduce((links, s) => goInside(links, s, goesOn), chain[0].links);
  const now = link => (goesOn.has(link) ? now(goesOn.get(link)) : link);
  // The innermost system knows most about a path, so its version counts.
  const paths = new Map(chain.flatMap(s => s.paths).map(({ title, steps }) => [title, { title, steps: steps.map(now) }]));
  return { id: system.id, title: chain[0].title, direction: chain[0].direction, parts: nest(chain[0].parts), links, paths: [...paths.values()] };
}

/** A link that ended at the box goes on to the part inside that it is really about, if there is a link that says so. Then it `continues` the old one. */
function goInside(links, { opener, links: inner, ...system }, goesOn) {
  const own = new Set(partsIn(system)), box = opener.part, after = [];
  for (const link of inner) {
    const inwards = own.has(link.to), same = l => !goesOn.has(l) && (inwards ? l.to === box && l.from === link.from : l.from === box && l.to === link.to);
    const candidates = own.has(link.to) === own.has(link.from) ? [] : links.filter(same), old = candidates.find(l => l.label === link.label) ?? candidates[0];
    // It is still the same arrow for the reader, so what could be read about it stays, unless there is something new to read.
    if (old) goesOn.set(old, hasMore(old) && !hasMore(link) ? { ...link, id: old.id, text: old.text, sources: old.sources } : { ...link, continues: old.id });
    else after.push(link);
  }
  return [...links.map(l => goesOn.get(l) ?? l), ...after];
}

/** Whether there is more to read about a part or a link than what the diagram shows. */
export const hasMore = ({ text, sources }) => Boolean(text || sources.length);

function build({ items, arrows, more }, newId, opener, around = new Map()) {
  const system = { id: newId(), title: more?.title, direction: more?.direction, opener };
  // Things are told apart by their name in the text. What already stands around the box is not drawn again inside it.
  const parts = new Map(around), links = new Map(), opening = [];
  const isAround = node => Boolean(node.statementId) && around.has(node.statementId);
  const end = item => (typeof item === 'string' ? pointedAt(item, parts) : parts.get(item.statementId));
  const addAll = nodes => nodes.filter(node => !isAround(node) || nodes.every(isAround)).map(add);
  const add = node => {
    const part = partOf(node, newId());
    parts.set(node.statementId, part);
    part.parts = addAll(list(node.props.items));
    if (node.props.more?.inside) opening.push([part, node.props.more.inside.props]);
    return part;
  };
  system.parts = addAll(items);
  system.links = arrows.map(node => {
    const { from, to, label, action, more } = node.props;
    const link = { id: newId(), from: end(from), to: end(to), label: label || action, action, dashed: false, text: more?.text, sources: list(more?.source) };
    if (!links.has(node.statementId)) links.set(node.statementId, link);
    return link;
  });
  system.paths = list(more?.traces).map(({ props }) => ({ title: props.title, steps: props.steps.map(step => links.get(step.statementId)) }));
  for (const [part, props] of opening) part.inside = build(props, newId, { system, part }, parts);
  return system;
}

function partOf({ typeName, props }, id) {
  const { title, question, kind, note, more } = props;
  return { id, form: FORMS[typeName], title: title ?? question, kind, type: more?.type, note, mark: more?.mark, outside: Boolean(more?.outside), text: more?.text, sources: list(more?.source), parts: [], inside: null };
}
