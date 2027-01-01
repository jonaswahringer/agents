/* Turns a system into markup: sizes come from the shapes, positions from the layout. */
import { arrange } from '../layout/diagram.mjs';
import { arrangeSequence } from '../layout/sequence.mjs';
import { SMALLEST_SCALE } from '../layout/widths.mjs';
import { hasMore, partsIn, sceneOf, systemsIn } from '../model/system.mjs';
import { html, markup } from './html.mjs';
import { prose } from './prose.mjs';
import { drawBorder, drawKey, drawLink, drawPart, drawTitle, familyOf, linkLabelSize, partSize } from './shapes.mjs';

/** A system with everything that opens from it. Each way it can look is in the page, and one shows at a time. `opens` picks the first one by the title of its box. */
export async function drawDiagram(system, { find, opens }) {
  const systems = systemsIn(system), first = systems.find(s => s.opener && opens(s.opener.part.title)) ?? system;
  return figure(await drawViews(system, first), systems.flatMap(s => drawDetails(s, find)));
}

export const drawSequence = conversation => figure([drawView(conversation, conversation, arrangeSequence(graphOf(conversation)), true)], []);

const figure = (views, details) => html`<figure class="diagram" data-diagram>${views}
${details.length ? html`<div class="details" aria-live="polite"><button class="close" data-close aria-label="Close">×</button>${details}</div>` : ''}</figure>`;

/** The view of a system, and after it those of what opens from it, which start from how it is arranged. */
async function drawViews(system, first, closed) {
  const scene = sceneOf(system), graph = graphOf(scene);
  const arrangements = await arrange(graph, scene.direction, closed && { ...closed, opened: system.opener.part.id });
  const inner = partsIn(system).filter(part => part.inside).map(part => drawViews(part.inside, first, { graph, arrangements }));
  return [drawView(system, scene, arrangements, system === first), ...(await Promise.all(inner)).flat()];
}

const holds = part => part.form === 'frame' || part.open;

/** What a layout has to know: what there is, and how large. */
function graphOf({ parts, links }) {
  const item = part => ({
    id: part.id, size: narrow => partSize(part, narrow), ...(part.form === 'choice' && { inset: 16 }),
    ...(holds(part) && { items: part.parts.map(item), direction: part.inside?.direction }),
  });
  return { items: parts.map(item), arrows: links.map(l => ({ id: l.id, from: l.from.id, to: l.to.id, label: l.label ? linkLabelSize(l) : null, continues: l.continues })) };
}

function drawView({ id }, scene, arrangements, shows) {
  const { title, links, paths } = scene;
  return html`<section class="view" data-view="${id}"${shows ? '' : markup(' hidden')}>
<header class="bar">${title ? html`<h3>${title}</h3>` : ''}
${paths.length ? html`<div class="chips" role="group" aria-label="Follow a path">${paths.map((p, i) => html`<button class="chip" data-trace="${i}" aria-pressed="false">${p.title}</button>`)}</div>` : ''}
<div class="zoom" role="group" aria-label="Zoom"><button data-zoom="-1" aria-label="Zoom out">−</button><button data-zoom="1" aria-label="Zoom in">+</button></div></header>
<div class="pan">${arrangements.map(a => drawArrangement(scene, a))}</div>${drawKey(links.map(l => l.action))}
${paths.map((p, i) => html`<ol class="steps" data-steps="${i}" hidden>${p.steps.map(l => html`<li data-step="${l.id}" tabindex="0">${l.from.title} → ${l.to.title}${l.label ? html` <span class="muted">${l.label}</span>` : ''}</li>`)}</ol>`)}</section>`;
}

/** Later parts lie on top: borders, arrows, the titles on the borders, and then everything else. */
function drawArrangement(scene, { widths, narrow, width, height, places, routes, columns = [] }) {
  const parts = partsIn(scene), onPath = new Set(scene.paths.flatMap(p => p.steps)), around = parts.filter(holds), others = parts.filter(p => !holds(p));
  return html`<svg class="tier ${widths.join(' ')}" viewBox="0 0 ${width} ${height}" data-width="${width}" style="max-width:${width}px;min-width:${Math.floor(width * SMALLEST_SCALE)}px" role="group" aria-label="${scene.title ?? (columns.length ? 'Sequence' : 'Diagram')}">
${columns.map(({ x, top }) => html`<line class="life" x1="${x}" x2="${x}" y1="${top}" y2="${height}"/>`)}
${around.map(p => drawBorder(p, places.get(p.id)))}
${scene.links.map(l => drawLink(l, routes.get(l.id), onPath.has(l)))}
${around.map(p => drawTitle(p, places.get(p.id), narrow))}
${others.map(p => drawPart(p, places.get(p.id), narrow))}</svg>`;
}

/** The cards that open beside a box or an arrow. */
function drawDetails(system, find) {
  const boxes = partsIn(system).filter(p => p.form === 'box');
  return [...boxes.map(box => drawBoxDetail(box, system, find)), ...system.links.filter(hasMore).map(link => drawLinkDetail(link, find))];
}

function drawBoxDetail(box, { links }, find) {
  const { id, title, kind, type, note, outside, mark, text, inside, sources } = box;
  const neighbours = links.filter(l => l.from === box || l.to === box);
  return html`<article class="detail kind-${familyOf(kind)}" data-for="${id}" hidden>
<h4>${title}</h4><p class="muted">${[type ?? kind, note, outside && 'outside', mark].filter(Boolean).join(' · ')}</p>
${text ? prose(text) : ''}${inside ? html`<button class="button" data-go="${inside.id}">open ${title} →</button><button class="button" data-go="${inside.id}" data-shut>close ${title} ×</button>` : ''}
${neighbours.length ? html`<ul class="links">${neighbours.map(l => html`<li>${l.from === box ? `→ ${l.to.title}` : `← ${l.from.title}`}${l.label ? html` <span class="muted">${l.label}</span>` : ''}</li>`)}</ul>` : ''}
${drawSources(sources, find)}</article>`;
}

function drawLinkDetail({ id, from, to, label, action, text, sources }, find) {
  return html`<article class="detail" data-for="${id}" hidden><h4>${from.title} → ${to.title}</h4>${label ? html`<p class="muted">${[...new Set([label, action])].filter(Boolean).join(' · ')}</p>` : ''}${text ? prose(text) : ''}${drawSources(sources, find)}</article>`;
}

const drawSources = (sources, find) => (sources.length ? html`<ul class="places" aria-label="In the code">${sources.map(find).map(({ place, url }) => html`<li>${url ? html`<a href="${url}" target="_blank" rel="noopener">${place}</a>` : place}</li>`)}</ul>` : '');
