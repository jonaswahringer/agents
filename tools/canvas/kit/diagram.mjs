import { html, markup } from '../src/html.mjs';
import { arrange, SMALLEST_SCALE } from '../src/layout.mjs';
import { component, slot, z } from './define.mjs';
import * as shape from './shapes.mjs';

const source = z.union([z.string(), z.array(z.string())]).optional();
const sourcesOf = more => [more?.source ?? []].flat();
const checkSources = ({ more }, say, find) => {
  for (const s of sourcesOf(more).filter(s => s != null)) { try { find(s); } catch (error) { say(error.message); } }
};
const drawSources = (more, page) => {
  const places = sourcesOf(more).map(page.find);
  return places.length ? html`<ul class="places" aria-label="In the code">${places.map(({ place, url }) => html`<li>${url ? html`<a href="${url}" target="_blank" rel="noopener">${place}</a>` : place}</li>`)}</ul>` : '';
};
/** Components are told apart by their name in the text, so the same box can be used in many places. */
const keyOf = node => node.statementId;

const Box = component('Box', 'A thing in a diagram. `kind` is the word above the title and sets its colour, so pick the most exact one: an agent is not a model, and a page is `web`, not `app`. If none is exact, take the closest and write the right word in `type`. `note` is one short line, such as its technology. The reader opens `text`, `source` and `inside` with a click.', {
  props: {
    title: z.string(), kind: z.enum(shape.KINDS), note: z.string().optional(),
    more: z.object({
      type: z.string().optional(), outside: z.boolean().optional(), mark: z.enum(Object.keys(shape.MARKS)).optional(),
      text: z.string().optional(), source, inside: slot('Diagram').optional(),
    }).optional(),
  },
  check: checkSources,
});

const Choice = component('Choice', 'A question where a flow splits. Label its arrows with the answers.', { props: { question: z.string() } });

const Frame = component('Frame', 'A border around things that belong together, such as one machine or one system. Frames can hold frames.', {
  props: { title: z.string(), items: z.array(slot('Item')) },
  check: ({ title, items }, say) => { if (!items.length) say(`"${title}" is empty`); },
});

const Arrow = component('Arrow', `A connection, from the one that acts. \`label\` is one to three words, such as "places order". \`action\` sets how the arrow looks, and is needed unless it leads to or from a step or a Choice: ${Object.entries(shape.ACTIONS).map(([name, { means }]) => `${name} = ${means}`).join('; ')}. asks and reads already show that something comes back, so don't draw a second arrow for the answer. Without a label the action is shown.`, {
  props: { from: slot('Item'), to: slot('Item'), label: z.string().optional(), action: z.enum(Object.keys(shape.ACTIONS)).optional(), more: z.object({ text: z.string().optional(), source }).optional() },
  check: checkSources,
});

const Trace = component('Trace', 'One path through a diagram that the reader can follow step by step, such as "a user signs in". Define its arrows by name and use the same names here, in order.', {
  props: { title: z.string(), steps: z.array(slot('Arrow')) },
});

const Diagram = component('Diagram', 'Boxes and arrows. They are placed automatically, in the order you list them. Keep it under 12 boxes: put the detail of a box into its `inside` diagram.', {
  props: {
    items: z.array(slot('Item')), arrows: z.array(slot('Arrow')),
    more: z.object({ title: z.string().optional(), direction: z.enum(['right', 'down']).optional(), traces: z.array(slot('Trace')).optional() }).optional(),
  },
  check({ items, arrows, more }, say) {
    if (!items.length) say('has no items');
    const known = new Set();
    (function walk(list) {
      for (const item of list) {
        const key = keyOf(item);
        if (key && known.has(key)) say(`"${key}" is in it twice`);
        known.add(key);
        if (item.typeName === 'Frame') walk(item.props.items);
      }
    })(items);
    for (const arrow of arrows) {
      for (const end of [arrow.props.from, arrow.props.to]) {
        const key = keyOf(end);
        if (!key) say(`an arrow points to a ${end.typeName} without a name. Define it in its own line first`);
        else if (!known.has(key)) say(`an arrow uses "${key}", which is not in the items`);
      }
    }
    for (const { props: { from, to, action } } of arrows) {
      const inFlow = [from, to].some(end => end.typeName === 'Choice' || end.props.kind === 'step');
      if (!action && !inFlow) say(`the arrow from "${from.props.title}" to "${to.props.title}" needs an action: ${Object.keys(shape.ACTIONS).join(', ')}`);
    }
    const drawn = new Set(arrows.map(keyOf));
    for (const { props: { title, steps } } of more?.traces ?? []) {
      if (!steps.length) say(`trace "${title}" has no steps`);
      if (steps.some(s => !keyOf(s) || !drawn.has(keyOf(s)))) say(`trace "${title}" has to use arrows of this diagram by name`);
    }
  },
  async draw(props, page) {
    const views = [];
    await drawView(props, page, views, null);
    return html`<figure class="diagram" data-diagram>${views}</figure>`;
  },
});

/** One diagram, and below it those inside its boxes. All are in the page, one shows at a time. */
async function drawView({ items, arrows, more = {} }, page, views, parent) {
  const id = page.id(), at = views.push(null) - 1;
  const ids = new Map(), nameOf = new Map();
  const entry = node => {
    const key = page.id();
    if (keyOf(node)) ids.set(keyOf(node), key);
    nameOf.set(key, node.props.title ?? node.props.question);
    const draw = { Box: shape.drawBox, Choice: shape.drawChoice, Frame: shape.drawFrame }[node.typeName];
    const size = { Box: shape.boxSize, Choice: shape.choiceSize, Frame: shape.frameSize }[node.typeName];
    return { id: key, node, draw, size: narrow => size(node.props, narrow), items: node.typeName === 'Frame' ? node.props.items.map(entry) : undefined };
  };
  const placed = items.map(entry);
  const all = placed.flatMap(function flat(e) { return [e, ...(e.items ?? []).flatMap(flat)]; });
  const opens = node => Boolean(node.props.more?.text || node.props.more?.source);
  const labelOf = ({ label, action }) => { const text = label || action; return { text, label: text ? shape.arrowLabelSize(text, action) : null }; };
  const lines = arrows.map(node => ({
    id: page.id(), key: keyOf(node), from: ids.get(keyOf(node.props.from)), to: ids.get(keyOf(node.props.to)),
    action: node.props.action, ...labelOf(node.props), opens: opens(node), more: node.props.more ?? {},
  }));

  const layouts = await arrange({ items: placed, arrows: lines }, more.direction);
  const pictures = layouts.map(l => html`<svg class="tier ${l.tiers.join(' ')}" viewBox="0 0 ${l.width} ${l.height}" data-width="${l.width}" style="max-width:${l.width}px;min-width:${Math.floor(l.width * SMALLEST_SCALE)}px" role="group" aria-label="${more.title ?? 'Diagram'}">
${all.filter(e => e.items).map(e => e.draw(e.node.props, l.places.get(e.id), e.id))}
${lines.map(a => { const r = l.routes.get(a.id); return shape.drawArrow({ text: a.text, action: a.action, more: a.opens }, r.points, r.label, a); })}
${all.filter(e => e.items).map(e => shape.drawFrameTitle(e.node.props, l.places.get(e.id)))}
${all.filter(e => !e.items).map(e => e.draw(e.node.props, l.places.get(e.id), e.id, l.narrow))}</svg>`);

  const details = [];
  for (const e of all.filter(e => e.node.typeName === 'Box')) {
    const { title, kind, note, more: box = {} } = e.node.props;
    const child = box.inside ? await drawView(box.inside.props, page, views, { id, title, back: parent ? parent.title : more.title ?? 'overview' }) : null;
    const links = lines.filter(a => a.from === e.id || a.to === e.id);
    details.push(html`<article class="detail kind-${shape.familyOf(kind)}" data-for="${e.id}"${child ? html` data-inside="${child}"` : ''} hidden>
<h4>${title}</h4><p class="muted">${[box.type ?? kind, note, box.outside && 'outside', box.mark].filter(Boolean).join(' · ')}</p>
${box.text ? page.prose(box.text) : ''}${child ? html`<button class="button" data-go="${child}">open ${title} →</button>` : ''}
${links.length ? html`<ul class="links">${links.map(a => html`<li>${a.from === e.id ? html`→ ${nameOf.get(a.to)}` : html`← ${nameOf.get(a.from)}`}${a.text ? html` <span class="muted">${a.text}</span>` : ''}</li>`)}</ul>` : ''}
${drawSources(box, page)}</article>`);
  }
  for (const a of lines.filter(a => a.more.text || a.more.source)) {
    details.push(html`<article class="detail" data-for="${a.id}" hidden><h4>${nameOf.get(a.from)} → ${nameOf.get(a.to)}</h4>${a.text ? html`<p class="muted">${[...new Set([a.text, a.action])].filter(Boolean).join(' · ')}</p>` : ''}${a.more.text ? page.prose(a.more.text) : ''}${drawSources(a.more, page)}</article>`);
  }

  const traces = (more.traces ?? []).map(({ props: { title, steps } }) => ({ title, steps: steps.map(s => lines.find(a => a.key === keyOf(s))) }));
  views[at] = html`<section class="view" data-view="${id}"${parent ? markup(' hidden') : ''}>
<header class="bar">${parent ? html`<button class="button" data-go="${parent.id}">← ${parent.back}</button><h3>${parent.title}</h3>` : more.title ? html`<h3>${more.title}</h3>` : ''}
${traces.length ? html`<div class="chips" role="group" aria-label="Follow a path">${traces.map((t, i) => html`<button class="chip" data-trace="${i}" aria-pressed="false">${t.title}</button>`)}</div>` : ''}
<div class="zoom" role="group" aria-label="Zoom"><button data-zoom="-1" aria-label="Zoom out">−</button><button data-zoom="1" aria-label="Zoom in">+</button></div></header>
<div class="pan">${pictures}</div>${shape.drawKey(lines.map(a => a.action))}
${traces.map((t, i) => html`<ol class="steps" data-steps="${i}" hidden>${t.steps.map(a => html`<li data-step="${a.id}" tabindex="0">${nameOf.get(a.from)} → ${nameOf.get(a.to)}${a.text ? html` <span class="muted">${a.text}</span>` : ''}</li>`)}</ol>`)}
<div class="details" aria-live="polite">${details.length ? html`<button class="close" data-close aria-label="Close">×</button>` : ''}${details}</div></section>`;
  return id;
}

export default [Diagram, Box, Choice, Frame, Arrow, Trace];
