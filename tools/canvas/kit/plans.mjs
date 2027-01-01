import { html } from '../drawing/html.mjs';
import { inline } from '../drawing/prose.mjs';
import { component, slot, z } from './define.mjs';
import { cell, drawCell } from './numbers.mjs';

const DAY = 86400000;
const STATES = { done: 'good', now: 'info', next: 'neutral', risk: 'warning' };
const dateOf = text => { const time = Date.parse(`${text}T00:00:00Z`); return /^\d{4}-\d\d-\d\d$/.test(text) && !Number.isNaN(time) && new Date(time).toISOString().startsWith(text) ? time : NaN; };
const write = (time, options = { day: 'numeric', month: 'short' }) => new Date(time).toLocaleDateString('en-GB', { timeZone: 'UTC', ...options });

const Span = component('Span', 'Work on a Timeline, from its first to its last day, written as "2027-01-31". Without an end it is a milestone.', {
  props: { title: z.string(), start: z.string(), end: z.string().optional(), state: z.enum(Object.keys(STATES)).optional() },
  check({ title, start, end }, say) {
    for (const date of [start, end]) if (date != null && Number.isNaN(dateOf(date))) say(`"${date}" of "${title}" is not a date like 2027-01-31`);
    if (end != null && dateOf(end) < dateOf(start)) say(`"${title}" ends before it starts`);
  },
});

const Timeline = component('Timeline', 'What happens when. `today` draws a line at that date.', {
  props: { spans: z.array(slot('Span')), more: z.object({ title: z.string().optional(), today: z.string().optional() }).optional() },
  check({ spans, more }, say) {
    if (!spans.length) say('has no spans');
    if (more?.today != null && Number.isNaN(dateOf(more.today))) say(`today is not a date like 2027-01-31`);
  },
  draw({ spans, more = {} }) {
    const rows = spans.map(({ props: s }) => ({ ...s, from: dateOf(s.start), to: dateOf(s.end ?? s.start) + DAY }));
    const today = more.today ? dateOf(more.today) : null;
    const low = Math.min(...rows.map(r => r.from), today ?? Infinity), high = Math.max(...rows.map(r => r.to), today ?? -Infinity);
    const at = time => ((time - low) / (high - low) * 100).toFixed(2);
    return html`<figure class="timeline">${more.title ? html`<figcaption><h3>${more.title}</h3></figcaption>` : ''}
<div class="grid-lines"><div>${dateTicks(low, high).map(t => html`<span style="left:${at(t.time)}%"><b>${t.label}</b></span>`)}${today != null ? html`<span class="today" style="left:${at(today)}%"><b>today</b></span>` : ''}</div></div>
${rows.map(r => html`<div class="span-row"><div class="span-name">${r.title}<span class="muted">${r.end && r.end !== r.start ? `${write(r.from)} → ${write(r.to - DAY)}` : write(r.from)}${r.state ? html` <em class="tone-${STATES[r.state]}">${r.state === 'risk' ? 'at risk' : r.state}</em>` : ''}</span></div>
<div class="span-track">${today != null ? html`<s style="left:${at(today)}%"></s>` : ''}<i class="tone-${STATES[r.state ?? 'next']}${r.end ? '' : ' milestone'}" style="left:${at(r.from)}%;${r.end ? `width:${(at(r.to) - at(r.from)).toFixed(2)}%` : ''}"></i></div></div>`)}</figure>`;
  },
});

/** Days, weeks, months or years: the finest that gives at most seven ticks. */
export function dateTicks(low, high) {
  const days = (high - low) / DAY;
  if (days <= 49) {
    const step = days <= 7 ? 1 : 7, ticks = [];
    // Weeks start on a Monday.
    let time = step === 7 ? low + ((8 - new Date(low).getUTCDay()) % 7) * DAY : low;
    for (; time < high; time += step * DAY) ticks.push({ time, label: write(time) });
    return ticks;
  }
  const months = days / 30.4, step = [1, 2, 3, 6, 12, 24, 60, 120].find(s => months / s <= 7) ?? 240, ticks = [];
  const date = new Date(low);
  for (let m = Math.ceil((date.getUTCMonth() + (date.getUTCDate() > 1 ? 1 : 0)) / step) * step, year = date.getUTCFullYear(); Date.UTC(year, m, 1) < high; m += step) {
    const time = Date.UTC(year, m, 1);
    ticks.push({ time, label: step >= 12 ? write(time, { year: 'numeric' }) : write(time, new Date(time).getUTCMonth() === 0 ? { month: 'short', year: 'numeric' } : { month: 'short' }) });
  }
  return ticks;
}

const Card = component('Card', 'One card of a Board.', {
  props: { title: z.string(), text: z.string().optional(), badge: slot('Badge').optional() },
  draw: async ({ title, text, badge }, page) => html`<li class="card"><b>${title}</b>${text ? html`<span class="muted">${inline(text)}</span>` : ''}${badge ? await page.draw(badge) : ''}</li>`,
});

const Column = component('Column', 'One column of a Board.', {
  props: { title: z.string(), cards: z.array(slot('Card')) },
  draw: async ({ title, cards }, page) => html`<section class="column"><h4>${title} <span class="muted">${cards.length}</span></h4><ul>${await page.draw(cards)}</ul></section>`,
});

const Board = component('Board', 'Cards in columns, such as work by state, or findings by importance.', {
  props: { columns: z.array(slot('Column')) },
  check: ({ columns }, say) => { if (!columns.length) say('has no columns'); },
  draw: async ({ columns }, page) => html`<div class="board">${await page.draw(columns)}</div>`,
});

const Row = component('Row', 'One thing to compare by, with a value for each option. Values are text, numbers or a Badge.', { props: { name: z.string(), values: z.array(cell()) } });

const Compare = component('Compare', 'Options side by side. `pick` is the name of the option you recommend.', {
  props: { options: z.array(z.string()), rows: z.array(slot('Row')), pick: z.string().optional() },
  check({ options, rows, pick }, say) {
    if (options.length < 2) say('needs at least two options');
    if (pick != null && !options.includes(pick)) say(`picks "${pick}", which is not an option`);
    for (const { props: { name, values } } of rows) if (values.length !== options.length) say(`"${name}" has ${values.length} values for ${options.length} options`);
  },
  async draw({ options, rows, pick }, page) {
    const picked = i => (options[i] === pick ? 'picked' : '');
    const body = await Promise.all(rows.map(async ({ props: { name, values } }) => html`<tr><th scope="row">${name}</th>${await Promise.all(values.map(async (v, i) => html`<td class="${picked(i)}">${await drawCell(v, page)}</td>`))}</tr>`));
    return html`<div class="wide"><table class="compare"><thead><tr><th></th>${options.map((o, i) => html`<th scope="col" class="${picked(i)}">${o}${picked(i) ? html`<em>our pick</em>` : ''}</th>`)}</tr></thead><tbody>${body}</tbody></table></div>`;
  },
});

export default [Timeline, Span, Board, Column, Card, Compare, Row];
