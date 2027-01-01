/* Turns a system into markup: sizes come from the shapes, positions from the layout. */
import { arrange } from '../layout/diagram.mjs';
import { arrangeSequence } from '../layout/sequence.mjs';
import { SMALLEST_SCALE } from '../layout/widths.mjs';
import { hasMore, partsIn, systemsIn } from '../model/system.mjs';
import { html, markup } from './html.mjs';
import { prose } from './prose.mjs';
import { drawFrameTitle, FRAME_PADDING, drawKey, drawLink, drawPart, familyOf, linkLabelSize, partSize } from './shapes.mjs';

/** A system with everything that opens from it. All of it is in the page, and one shows at a time. */
export async function drawDiagram(system, find) {
  return figure(await Promise.all(systemsIn(system).map(async s => drawView(s, await arrange(graphOf(s), s.direction), drawDetails(s, find)))));
}

export const drawSequence = conversation => figure(drawView(conversation, arrangeSequence(graphOf(conversation)), []));

const figure = views => html`<figure class="diagram" data-diagram>${views}</figure>`;

/** What a layout has to know: what there is, and how large. */
function graphOf({ parts, links }) {
  const item = part => ({ id: part.id, size: narrow => partSize(part, narrow), ...(part.form === 'frame' && { padding: FRAME_PADDING, items: part.parts.map(item) }) });
  return { items: parts.map(item), arrows: links.map(l => ({ id: l.id, from: l.from.id, to: l.to.id, label: l.label ? linkLabelSize(l) : null })) };
}

/** What stands above a view: the name of the box it opened from, or its own. */
const headingOf = ({ opener, title }) => (opener ? opener.part.title : title);

function drawView(system, arrangements, details) {
  const { id, opener, links, paths } = system, heading = headingOf(system);
  return html`<section class="view" data-view="${id}"${opener ? markup(' hidden') : ''}>
<header class="bar">${opener ? html`<button class="button" data-go="${opener.system.id}">← ${headingOf(opener.system) ?? 'overview'}</button>` : ''}${opener || heading ? html`<h3>${heading}</h3>` : ''}
${paths.length ? html`<div class="chips" role="group" aria-label="Follow a path">${paths.map((p, i) => html`<button class="chip" data-trace="${i}" aria-pressed="false">${p.title}</button>`)}</div>` : ''}
<div class="zoom" role="group" aria-label="Zoom"><button data-zoom="-1" aria-label="Zoom out">−</button><button data-zoom="1" aria-label="Zoom in">+</button></div></header>
<div class="pan">${arrangements.map(a => drawArrangement(system, a))}</div>${drawKey(links.map(l => l.action))}
${paths.map((p, i) => html`<ol class="steps" data-steps="${i}" hidden>${p.steps.map(l => html`<li data-step="${l.id}" tabindex="0">${l.from.title} → ${l.to.title}${l.label ? html` <span class="muted">${l.label}</span>` : ''}</li>`)}</ol>`)}
${details.length ? html`<div class="details" aria-live="polite"><button class="close" data-close aria-label="Close">×</button>${details}</div>` : ''}</section>`;
}

/** Later parts lie on top: frames, arrows, the titles of frames, and then everything else. */
function drawArrangement(system, { widths, narrow, width, height, places, routes, columns = [] }) {
  const parts = partsIn(system), frames = parts.filter(p => p.form === 'frame'), others = parts.filter(p => p.form !== 'frame');
  return html`<svg class="tier ${widths.join(' ')}" viewBox="0 0 ${width} ${height}" data-width="${width}" style="max-width:${width}px;min-width:${Math.floor(width * SMALLEST_SCALE)}px" role="group" aria-label="${system.title ?? headingOf(system) ?? (columns.length ? 'Sequence' : 'Diagram')}">
${columns.map(({ x, top }) => html`<line class="life" x1="${x}" x2="${x}" y1="${top}" y2="${height}"/>`)}
${frames.map(p => drawPart(p, places.get(p.id), narrow))}
${system.links.map(l => drawLink(l, routes.get(l.id)))}
${frames.map(p => drawFrameTitle(p, places.get(p.id)))}
${others.map(p => drawPart(p, places.get(p.id), narrow))}</svg>`;
}

/** The cards that open beside a box or an arrow. */
function drawDetails(system, find) {
  const boxes = partsIn(system).filter(p => p.form === 'box');
  return [...boxes.map(box => drawBoxDetail(box, system.links, find)), ...system.links.filter(hasMore).map(link => drawLinkDetail(link, find))];
}

function drawBoxDetail(box, links, find) {
  const { id, title, kind, type, note, outside, mark, text, inside, sources } = box;
  const neighbours = links.filter(l => l.from === box || l.to === box);
  return html`<article class="detail kind-${familyOf(kind)}" data-for="${id}"${inside ? html` data-inside="${inside.id}"` : ''} hidden>
<h4>${title}</h4><p class="muted">${[type ?? kind, note, outside && 'outside', mark].filter(Boolean).join(' · ')}</p>
${text ? prose(text) : ''}${inside ? html`<button class="button" data-go="${inside.id}">open ${title} →</button>` : ''}
${neighbours.length ? html`<ul class="links">${neighbours.map(l => html`<li>${l.from === box ? `→ ${l.to.title}` : `← ${l.from.title}`}${l.label ? html` <span class="muted">${l.label}</span>` : ''}</li>`)}</ul>` : ''}
${drawSources(sources, find)}</article>`;
}

function drawLinkDetail({ id, from, to, label, action, text, sources }, find) {
  return html`<article class="detail" data-for="${id}" hidden><h4>${from.title} → ${to.title}</h4>${label ? html`<p class="muted">${[...new Set([label, action])].filter(Boolean).join(' · ')}</p>` : ''}${text ? prose(text) : ''}${drawSources(sources, find)}</article>`;
}

const drawSources = (sources, find) => (sources.length ? html`<ul class="places" aria-label="In the code">${sources.map(find).map(({ place, url }) => html`<li>${url ? html`<a href="${url}" target="_blank" rel="noopener">${place}</a>` : place}</li>`)}</ul>` : '');
