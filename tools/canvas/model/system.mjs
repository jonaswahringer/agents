/* What a diagram is about: parts, the links between them, and the paths through them.
   Nothing here knows how any of it looks or where it goes.

   system  { id, title, direction, parts, links, paths, opener }    opener: { system, part } that it opens from, or null
   part    { id, form: box | choice | frame, title, kind, type, note, mark, outside, text, sources, parts, inside }
           parts: what a frame holds    inside: the system that opens, or null
   link    { id, from, to, label, action, dashed, text, sources }   from and to are parts
   path    { title, steps }                                         steps are links */

const FORMS = { Box: 'box', Choice: 'choice', Frame: 'frame' };
const list = value => [value ?? []].flat();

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

/** Whether there is more to read about a part or a link than what the diagram shows. */
export const hasMore = ({ text, sources }) => Boolean(text || sources.length);

function build({ items, arrows, more }, newId, opener) {
  const system = { id: newId(), title: more?.title, direction: more?.direction, opener };
  // Things are told apart by their name in the text, so the same box can be used in many diagrams.
  const parts = new Map(), links = new Map(), opening = [];
  const add = node => {
    const part = partOf(node, newId());
    parts.set(node.statementId, part);
    part.parts = list(node.props.items).map(add);
    if (node.props.more?.inside) opening.push([part, node.props.more.inside.props]);
    return part;
  };
  system.parts = items.map(add);
  system.links = arrows.map(node => {
    const { from, to, label, action, more } = node.props;
    const link = { id: newId(), from: parts.get(from.statementId), to: parts.get(to.statementId), label: label || action, action, dashed: false, text: more?.text, sources: list(more?.source) };
    if (!links.has(node.statementId)) links.set(node.statementId, link);
    return link;
  });
  system.paths = list(more?.traces).map(({ props }) => ({ title: props.title, steps: props.steps.map(step => links.get(step.statementId)) }));
  for (const [part, props] of opening) part.inside = build(props, newId, { system, part });
  return system;
}

function partOf({ typeName, props }, id) {
  const { title, question, kind, note, more } = props;
  return { id, form: FORMS[typeName], title: title ?? question, kind, type: more?.type, note, mark: more?.mark, outside: Boolean(more?.outside), text: more?.text, sources: list(more?.source), parts: [], inside: null };
}
