/* How boxes and arrows look. Diagram and Sequence share it. */
import { html, markup } from '../src/html.mjs';
import { textWidth, wrap } from '../src/text.mjs';

/** What a box can be, by colour. The reader sees the word, so there is no general one like "code". */
const FAMILIES = {
  person: ['person'],
  code: ['app', 'web', 'mobile', 'frontend', 'backend', 'service', 'server', 'api', 'job', 'command', 'library', 'module'],
  data: ['database', 'file', 'storage', 'queue', 'cache'],
  model: ['agent', 'model'],
  step: ['step'],
};
export const KINDS = Object.values(FAMILIES).flat();
export const familyOf = kind => Object.keys(FAMILIES).find(family => FAMILIES[family].includes(kind));
export const MARKS = { new: 'good', changed: 'info', removed: 'neutral', problem: 'bad' };
const PAD = 12, TITLE = 15, NOTE = 12, LABEL = 11, LABEL_SPACING = 1.1;

const kindLine = ({ kind, more = {} }) => ({ label: (more.type ?? (kind === 'step' ? '' : kind)).toUpperCase(), mark: more.mark?.toUpperCase(), corner: more.inside ? 'open →' : more.text || more.source ? 'details' : '' });
const labelWidth = text => textWidth(text, LABEL, LABEL_SPACING);
/** Where the title starts. A step says nothing about itself, so it has no line above its title. */
const titleTop = ({ label, mark, corner }) => (label || mark || corner ? 42 : 25);

function boxText(box, narrow) {
  const room = narrow ? 128 : 180;
  return { title: wrap(box.title, TITLE, room), note: box.note ? wrap(box.note, NOTE, room) : [] };
}

export function boxSize(box, narrow) {
  const { title, note } = boxText(box, narrow), line = kindLine(box), { label, mark, corner } = line;
  const first = labelWidth(label) + (mark ? 8 + labelWidth(mark) : 0) + (corner ? 14 + labelWidth(corner) : 0);
  const widest = Math.max(first, ...title.map(t => textWidth(t, TITLE)), ...note.map(t => textWidth(t, NOTE)));
  return { width: Math.max(108, Math.ceil(widest) + PAD * 2), height: titleTop(line) - 4 + title.length * 19 + (note.length ? 3 + note.length * 16 : 0) };
}

export function drawBox(box, { x, y, width, height }, id, narrow) {
  const { title, note } = boxText(box, narrow), line = kindLine(box), { label, mark, corner } = line, { more = {} } = box, top = y + titleTop(line);
  const says = [box.title, more.type ?? box.kind, more.mark, box.note, more.inside ? 'has an inside view' : ''].filter(Boolean).join(', ');
  return html`<g class="node kind-${familyOf(box.kind)}${more.outside ? ' outside' : ''}${more.mark === 'removed' ? ' removed' : ''}" data-id="${id}" tabindex="0" role="button" aria-label="${says}"><rect x="${x}" y="${y}" width="${width}" height="${height}" rx="8"/>
${label || mark ? html`<text class="kind" x="${x + PAD}" y="${y + 21}">${label}${mark ? html`<tspan class="tone-${MARKS[more.mark]}"${label ? markup(' dx="8"') : ''}>${mark}</tspan>` : ''}</text>` : ''}
${title.map((t, i) => html`<text class="name" x="${x + PAD}" y="${top + i * 19}">${t}</text>`)}
${note.map((t, i) => html`<text class="note" x="${x + PAD}" y="${top + title.length * 19 + i * 16}">${t}</text>`)}
${corner ? html`<text class="corner" x="${x + width - PAD}" y="${y + 21}" text-anchor="end"${more.inside ? markup(' data-open') : ''}>${corner}</text>` : ''}</g>`;
}

const question = (choice, narrow) => wrap(choice.question, 13, narrow ? 110 : 150);

export function choiceSize(choice, narrow) {
  const lines = question(choice, narrow);
  return { width: Math.ceil(Math.max(64, ...lines.map(t => textWidth(t, 13)))) + 52, height: 28 + lines.length * 18 };
}

export function drawChoice(choice, { x, y, width, height }, id, narrow) {
  const lines = question(choice, narrow), tip = 16;
  const corners = [[x, y + height / 2], [x + tip, y], [x + width - tip, y], [x + width, y + height / 2], [x + width - tip, y + height], [x + tip, y + height]];
  return html`<g class="node choice" data-id="${id}" tabindex="0" role="button" aria-label="${choice.question}"><polygon points="${corners.join(' ')}"/>
${lines.map((t, i) => html`<text class="question" x="${x + width / 2}" y="${y + 27 + i * 18}" text-anchor="middle">${t}</text>`)}</g>`;
}

export const frameSize = frame => ({ width: Math.ceil(labelWidth(frame.title.toUpperCase())) + 32 });

export const drawFrame = (frame, { x, y, width, height }, id) => html`<g class="frame" data-id="${id}"><rect x="${x}" y="${y}" width="${width}" height="${height}" rx="8"/></g>`;
/** Comes after the arrows, so that none runs through it. */
export const drawFrameTitle = (frame, { x, y }) => html`<text class="frame-title" x="${x + 16}" y="${y + 25}">${frame.title.toUpperCase()}</text>`;

export const arrowLabelSize = label => ({ width: Math.ceil(textWidth(label, NOTE)) + 8, height: 18 });

/** One arrow. `label` is the top left corner of its text, which is underlined like a link when there is more to read. */
export function drawArrow({ text, dashed, more }, points, label, { id, from, to }) {
  const end = points.at(-1), before = points.at(-2);
  const angle = Math.atan2(end.y - before.y, end.x - before.x) * 180 / Math.PI;
  const start = startOf(points);
  return html`<g class="arrow${dashed ? ' dashed' : ''}${more ? ' more' : ''}" data-id="${id}" data-from="${from}" data-to="${to}"${more ? markup(' tabindex="0" role="button"') : ''}>${more ? html`<path class="hit" d="${curve(points)}"/>` : ''}<path d="${curve(points)}"/><polygon points="0,0 -9,-4.5 -9,4.5" transform="translate(${end.x} ${end.y}) rotate(${angle})"/>${label ? html`<text class="label" x="${label.x + 4}" y="${label.y + 12}">${text}</text>${more ? html`<line class="under" x1="${label.x + 4}" x2="${label.x + 4 + textWidth(text, NOTE)}" y1="${label.y + 16}" y2="${label.y + 16}"/>` : ''}` : ''}<g class="number" transform="translate(${start.x} ${start.y})" hidden><rect y="-8" height="16" rx="2"/><text y="4" text-anchor="middle"></text></g></g>`;
}

function curve(points, radius = 8) {
  let d = `M${points[0].x},${points[0].y}`;
  for (let i = 1; i < points.length - 1; i++) {
    const [a, b, c] = points.slice(i - 1, i + 2);
    const towards = p => {
      const length = Math.hypot(p.x - b.x, p.y - b.y), r = Math.min(radius, length / 2);
      return length ? `${b.x + (p.x - b.x) / length * r},${b.y + (p.y - b.y) / length * r}` : `${b.x},${b.y}`;
    };
    d += `L${towards(a)}Q${b.x},${b.y} ${towards(c)}`;
  }
  return `${d}L${points.at(-1).x},${points.at(-1).y}`;
}

/** Just after the start of an arrow. Labels keep away from there, and so do other arrows. */
function startOf([a, b]) {
  const length = Math.hypot(b.x - a.x, b.y - a.y) || 1, away = Math.min(13, length);
  return { x: a.x + (b.x - a.x) / length * away, y: a.y + (b.y - a.y) / length * away };
}
