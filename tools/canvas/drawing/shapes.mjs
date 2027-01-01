/* How parts and links look, and how large they are. */
import { hasMore } from '../model/system.mjs';
import { html, markup } from './html.mjs';
import { textWidth, wrap } from './text.mjs';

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

/** The size of a part. A narrow one breaks its text earlier. */
export const partSize = (part, narrow) => ({ box: boxSize, choice: choiceSize, frame: frameSize })[part.form](part, narrow);
export const drawPart = (part, place, narrow) => ({ box: drawBox, choice: drawChoice, frame: drawFrame })[part.form](part, place, narrow);

const kindLine = box => ({ label: (box.type ?? (box.kind === 'step' ? '' : box.kind)).toUpperCase(), mark: box.mark?.toUpperCase(), corners: [box.inside && 'open →', hasMore(box) && 'details'].filter(Boolean) });
const labelWidth = text => textWidth(text, LABEL, LABEL_SPACING);
/** Where the title starts. A step says nothing about itself, so it has no line above its title. */
const titleTop = ({ label, mark, corners }) => (label || mark || corners.length ? 42 : 25);
/** How much of the first line the corners take, from the right. */
const cornerWidth = corners => corners.reduce((sum, c) => sum + 14 + labelWidth(c), 0);

function boxText(box, narrow) {
  const room = narrow ? 128 : 180;
  return { title: wrap(box.title, TITLE, room), note: box.note ? wrap(box.note, NOTE, room) : [] };
}

function boxSize(box, narrow) {
  const { title, note } = boxText(box, narrow), line = kindLine(box), { label, mark, corners } = line;
  const first = labelWidth(label) + (mark ? 8 + labelWidth(mark) : 0) + cornerWidth(corners);
  const widest = Math.max(first, ...title.map(t => textWidth(t, TITLE)), ...note.map(t => textWidth(t, NOTE)));
  return { width: Math.max(108, Math.ceil(widest) + PAD * 2), height: titleTop(line) - 4 + title.length * 19 + (note.length ? 3 + note.length * 16 : 0) };
}

function drawBox(box, { x, y, width, height }, narrow) {
  const { title, note } = boxText(box, narrow), line = kindLine(box), { label, mark, corners } = line, top = y + titleTop(line);
  const says = [box.title, box.type ?? box.kind, box.mark, box.note, box.inside ? 'has an inside view' : ''].filter(Boolean).join(', ');
  return html`<g class="node kind-${familyOf(box.kind)}${box.outside ? ' outside' : ''}${box.mark === 'removed' ? ' removed' : ''}" data-id="${box.id}" tabindex="0" role="button" aria-label="${says}"><rect x="${x}" y="${y}" width="${width}" height="${height}" rx="8"/>
${label || mark ? html`<text class="kind" x="${x + PAD}" y="${y + 21}">${label}${mark ? html`<tspan class="tone-${MARKS[box.mark]}"${label ? markup(' dx="8"') : ''}>${mark}</tspan>` : ''}</text>` : ''}
${title.map((t, i) => html`<text class="name" x="${x + PAD}" y="${top + i * 19}">${t}</text>`)}
${note.map((t, i) => html`<text class="note" x="${x + PAD}" y="${top + title.length * 19 + i * 16}">${t}</text>`)}
${corners.map((c, i) => html`<text class="corner" x="${x + width - PAD - cornerWidth(corners.slice(0, i))}" y="${y + 21}" text-anchor="end"${c === 'details' ? '' : markup(' data-open')}>${c}</text>`)}</g>`;
}

const question = (choice, narrow) => wrap(choice.title, 13, narrow ? 110 : 150);

function choiceSize(choice, narrow) {
  const lines = question(choice, narrow);
  return { width: Math.ceil(Math.max(64, ...lines.map(t => textWidth(t, 13)))) + 52, height: 28 + lines.length * 18 };
}

function drawChoice(choice, { x, y, width, height }, narrow) {
  const lines = question(choice, narrow), tip = 16;
  const corners = [[x, y + height / 2], [x + tip, y], [x + width - tip, y], [x + width, y + height / 2], [x + width - tip, y + height], [x + tip, y + height]];
  return html`<g class="node choice" data-id="${choice.id}" tabindex="0" role="button" aria-label="${choice.title}"><polygon points="${corners.join(' ')}"/>
${lines.map((t, i) => html`<text class="question" x="${x + width / 2}" y="${y + 27 + i * 18}" text-anchor="middle">${t}</text>`)}</g>`;
}

/** Room around what a frame holds. Its title stands in the top part. */
export const FRAME_PADDING = { top: 40, left: 16, bottom: 16, right: 16 };
const frameSize = frame => ({ width: Math.ceil(labelWidth(frame.title.toUpperCase())) + 32 });

const drawFrame = (frame, { x, y, width, height }) => html`<g class="frame" data-id="${frame.id}"><rect x="${x}" y="${y}" width="${width}" height="${height}" rx="8"/></g>`;
/** Comes after the arrows, so that none runs through it. */
export const drawFrameTitle = (frame, { x, y }) => html`<text class="frame-title" x="${x + 16}" y="${y + 25}">${frame.title.toUpperCase()}</text>`;

/** What an arrow can do. Two tips: something comes back. Dashed: the lighter one of the two. */
export const ACTIONS = {
  asks: { back: true, means: 'waits for the answer' },
  reads: { back: true, dashed: true, means: 'gets data, changes nothing' },
  writes: { means: 'changes data' },
  sends: { dashed: true, means: 'hands over, does not wait' },
  starts: { sign: 'play', means: 'makes it run' },
  uses: { sign: 'gear', means: 'needs it' },
};
const SIGNS = {
  play: markup('<path class="solid" d="M-3.2,-4.6L4.4,0L-3.2,4.6Z"/>'),
  gear: markup(`<circle r="3.1"/>${Array.from({ length: 8 }, (_, i) => `<path d="M0,-3.6V-5.6" transform="rotate(${i * 45})"/>`).join('')}`),
};
const SIGN = 16;
const sign = (action, x, y) => (ACTIONS[action]?.sign ? html`<g class="sign" transform="translate(${x + 6} ${y})">${SIGNS[ACTIONS[action].sign]}</g>` : '');
const indent = action => (ACTIONS[action]?.sign ? SIGN : 0);

export const linkLabelSize = ({ label, action }) => ({ width: Math.ceil(textWidth(label, NOTE)) + indent(action) + 8, height: 18 });

const tip = (at, from, back) => html`<polygon${back ? markup(' class="back"') : ''} points="0,0 -10,-5 -10,5" transform="translate(${at.x} ${at.y}) rotate(${Math.atan2(at.y - from.y, at.x - from.x) * 180 / Math.PI})"/>`;

/** The arrow of a link, along its route. Its label is underlined when there is more to read. */
export function drawLink(link, { points, label }) {
  const { id, from, to, label: text, action, dashed } = link, more = hasMore(link);
  const { back } = ACTIONS[action] ?? {}, start = startOf(points, back ? 21 : 13), x = label && label.x + 4 + indent(action);
  return html`<g class="arrow${dashed || ACTIONS[action]?.dashed ? ' dashed' : ''}${more ? ' more' : ''}" data-id="${id}" data-from="${from.id}" data-to="${to.id}"${more ? markup(' tabindex="0" role="button"') : ''}>${more ? html`<path class="hit" d="${curve(points)}"/>` : ''}<path class="line" d="${curve(points)}"/>${back ? tip(points[0], points[1], true) : ''}${tip(points.at(-1), points.at(-2))}${label ? html`${sign(action, label.x + 4, label.y + 8)}<text class="label" x="${x}" y="${label.y + 12}">${text}</text>${more ? html`<line class="under" x1="${x}" x2="${x + textWidth(text, NOTE)}" y1="${label.y + 16}" y2="${label.y + 16}"/>` : ''}` : ''}<g class="number" transform="translate(${start.x} ${start.y})" hidden><rect y="-8" height="16" rx="2"/><text y="4" text-anchor="middle"></text></g></g>`;
}

/** Explains the arrows a diagram has. */
export function drawKey(actions) {
  const used = Object.keys(ACTIONS).filter(a => actions.includes(a));
  if (!used.length) return '';
  const ends = [{ x: 1, y: 8 }, { x: 45, y: 8 }];
  return html`<ul class="key">${used.map(a => html`<li><svg width="${46 + indent(a) + 4}" height="16" aria-hidden="true">${sign(a, 51, 8)}<g class="arrow${ACTIONS[a].dashed ? ' dashed' : ''}"><path class="line" d="${curve(ends)}"/>${ACTIONS[a].back ? tip(ends[0], ends[1], true) : ''}${tip(ends[1], ends[0])}</g></svg><b>${a}</b> ${ACTIONS[a].means}</li>`)}</ul>`;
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
function startOf([a, b], far) {
  const length = Math.hypot(b.x - a.x, b.y - a.y) || 1, away = Math.min(far, length);
  return { x: a.x + (b.x - a.x) / length * away, y: a.y + (b.y - a.y) / length * away };
}
