import { html } from '../src/html.mjs';
import { SMALLEST_SCALE } from '../src/layout.mjs';
import { component, slot, z } from './define.mjs';
import { arrowLabelSize, boxSize, drawArrow, drawBox } from './shapes.mjs';

const Message = component('Message', 'One message, top to bottom in time. `reply` draws it dashed. From and to can be the same box.', {
  props: { from: slot('Box'), to: slot('Box'), label: z.string(), more: z.object({ reply: z.boolean().optional() }).optional() },
});

const Sequence = component('Sequence', 'Who talks to whom, in which order. Use it when the order matters more than the structure. Two to six boxes.', {
  props: { parts: z.array(slot('Box')), messages: z.array(slot('Message')), title: z.string().optional() },
  check({ parts, messages }, say) {
    const known = new Set(parts.map(p => p.statementId).filter(Boolean));
    if (parts.length < 2) say('needs at least two boxes');
    if (known.size < parts.length) say('needs different boxes, each defined in its own line');
    for (const { props } of messages) for (const end of [props.from, props.to]) {
      if (!known.has(end.statementId)) say(`a message uses "${end.statementId ?? end.props.title}", which is not one of its boxes`);
    }
  },
  draw({ parts, messages, title }, page) {
    // The tooltip corner of a box has no meaning here, so only its text is drawn.
    const boxes = parts.map(p => ({ id: page.id(), key: p.statementId, props: { ...p.props, more: { ...p.props.more, inside: undefined, text: undefined, source: undefined } } }));
    const rows = messages.map(m => ({
      id: page.id(), from: boxes.findIndex(b => b.key === m.props.from.statementId), to: boxes.findIndex(b => b.key === m.props.to.statementId),
      text: m.props.label, dashed: m.props.more?.reply, size: arrowLabelSize(m.props.label),
    }));
    const layouts = [false, true].map(narrow => arrangeSequence(boxes, rows, narrow));
    const tiers = layouts[1].width < layouts[0].width ? ['m l', 's'] : ['s m l'];
    return html`<figure class="diagram" data-diagram><section class="view"><header class="bar">${title ? html`<h3>${title}</h3>` : ''}<div class="zoom" role="group" aria-label="Zoom"><button data-zoom="-1" aria-label="Zoom out">−</button><button data-zoom="1" aria-label="Zoom in">+</button></div></header>
<div class="pan">${tiers.map((tier, i) => {
      const { width, height, top, xs, sizes } = layouts[i];
      return html`<svg class="tier ${tier}" viewBox="0 0 ${width} ${height}" data-width="${width}" style="max-width:${width}px;min-width:${Math.floor(width * SMALLEST_SCALE)}px" role="group" aria-label="${title ?? 'Sequence'}">
${xs.map(x => html`<line class="life" x1="${x}" x2="${x}" y1="${top}" y2="${height}"/>`)}
${rows.map((r, n) => drawMessage(r, n, xs, top, boxes))}
${boxes.map((b, n) => drawBox(b.props, { x: xs[n] - sizes[n].width / 2, y: top - sizes[n].height, ...sizes[n] }, b.id, i === 1))}</svg>`;
    })}</div></section></figure>`;
  },
});

const ROW = 46;

function arrangeSequence(boxes, rows, narrow) {
  const sizes = boxes.map(b => boxSize(b.props, narrow)), top = Math.max(...sizes.map(s => s.height)) + 1;
  const gaps = sizes.slice(1).map((s, i) => (sizes[i].width + s.width) / 2 + (narrow ? 16 : 28));
  // A label has to fit between the two lines it connects. Short spans first, so that long ones only widen what is still missing.
  const spans = rows.filter(r => r.from !== r.to).map(r => ({ a: Math.min(r.from, r.to), b: Math.max(r.from, r.to), need: r.size.width + 28 })).sort((p, q) => (p.b - p.a) - (q.b - q.a));
  for (const { a, b, need } of spans) {
    const have = gaps.slice(a, b).reduce((sum, g) => sum + g, 0);
    if (have < need) for (let i = a; i < b; i++) gaps[i] += (need - have) / (b - a);
  }
  // A message to itself has its label on the right, where the next line must not cross it.
  for (const r of rows) if (r.from === r.to && r.from < gaps.length) gaps[r.from] = Math.max(gaps[r.from], r.size.width + 48);
  const xs = [sizes[0].width / 2 + 1];
  for (const gap of gaps) xs.push(xs.at(-1) + gap);
  const loops = rows.filter(r => r.from === r.to).map(r => xs[r.from] + 40 + r.size.width);
  return { sizes, top, xs, width: Math.ceil(Math.max(xs.at(-1) + sizes.at(-1).width / 2 + 1, ...loops)), height: top + rows.length * ROW + 24 };
}

function drawMessage(row, index, xs, top, boxes) {
  const y = top + index * ROW + 38, a = xs[row.from], b = xs[row.to];
  const self = row.from === row.to;
  const points = self ? [{ x: a, y: y - 14 }, { x: a + 28, y: y - 14 }, { x: a + 28, y: y + 6 }, { x: a, y: y + 6 }] : [{ x: a, y }, { x: b, y }];
  const label = self ? { x: a + 36, y: y - 12 } : { x: (a + b) / 2 - row.size.width / 2, y: y - 20 };
  return drawArrow(row, points, label, { id: row.id, from: boxes[row.from].id, to: boxes[row.to].id });
}

export default [Sequence, Message];
