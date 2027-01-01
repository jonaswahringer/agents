/* Numbers: stats, charts, tables. Colours follow the order of the series and never mean a status. */
import { html } from '../drawing/html.mjs';
import { inline } from '../drawing/prose.mjs';
import { component, slot, z } from './define.mjs';

export const TONES = ['neutral', 'info', 'good', 'warning', 'bad'];
const SERIES = ['code', 'data', 'model', 'highlight'];

const inUnit = (text, unit = '') => (/^[$€£]$/.test(unit) ? `${text.startsWith('−') ? '−' : ''}${unit}${text.replace('−', '')}` : `${text}${/^\p{L}{2}/u.test(unit.normalize()) ? '\u00a0' : ''}${unit}`);
/** Shows every number as it was written. 15 digits drop what adding up fractions leaves behind. */
const write = (value, unit, options) => inUnit(value.toLocaleString('en-US', { ...(Number.isInteger(value) ? { maximumFractionDigits: 4 } : { maximumSignificantDigits: 15 }), ...options }).replace('-', '−'), unit);
/** Ticks stay short: 20K instead of 20,000. */
const writeTick = (value, unit, top) => write(value, unit, top >= 10000 ? { notation: 'compact' } : {});

const legend = names => html`<div class="legend">${names.map((name, i) => html`<span class="series-${SERIES[i]}"><i></i>${name}</span>`)}</div>`;

const Badge = component('Badge', 'A short status word. Use it in tables, cards and comparisons.', {
  props: { text: z.string(), tone: z.enum(TONES).optional() },
  draw: ({ text, tone = 'neutral' }) => html`<span class="badge tone-${tone}"><i></i>${text}</span>`,
});

const Stat = component('Stat', 'One headline number, already written with its unit: "1.9×", "$0.0215". `change` says what moved ("16.6s → 8.7s"), `good` colours it, `trend` draws a small line, oldest first.', {
  props: { value: z.string(), label: z.string(), more: z.object({ change: z.string().optional(), good: z.boolean().optional(), trend: z.array(z.number()).optional() }).optional() },
  check: ({ more }, say) => { if (more?.trend?.length === 1) say('a trend needs at least two numbers'); },
  draw({ value, label, more = {} }) {
    const tone = more.good == null ? 'neutral' : more.good ? 'good' : 'bad';
    return html`<div class="stat"><span class="muted">${label}</span><strong>${value}</strong>${more.change ? html`<span class="change tone-${tone}">${more.change}</span>` : ''}${more.trend ? spark(more.trend) : ''}</div>`;
  },
});

const Stats = component('Stats', 'A row of two to four headline numbers.', {
  props: { items: z.array(slot('Stat')) },
  check: ({ items }, say) => { if (!items.length || items.length > 4) say(`shows one to four numbers, not ${items.length}. Put the rest into a Table`); },
  draw: async ({ items }, page) => html`<div class="stats">${await page.draw(items)}</div>`,
});

function spark(values) {
  const low = Math.min(...values), range = Math.max(...values) - low || 1;
  const points = values.map((v, i) => [i / (values.length - 1) * 100, 26 - (v - low) / range * 24]);
  return html`<svg class="spark" viewBox="0 0 100 28" preserveAspectRatio="none" role="img" aria-label="Trend: ${values.join(', ')}"><polyline points="${points.join(' ')}"/></svg>`;
}

const Bar = component('Bar', 'One row of Bars. Give a list of values when the bars have `parts`.', { props: { label: z.string(), value: z.union([z.number(), z.array(z.number())]) } });

const Bars = component('Bars', 'Compares amounts. Bars are horizontal and start at zero. Sort them, unless the rows have an order of their own. `parts` names the pieces of stacked bars, at most four. `unit` comes after the number, currencies before it.', {
  props: { rows: z.array(slot('Bar')), more: z.object({ title: z.string().optional(), unit: z.string().optional(), parts: z.array(z.string()).optional(), max: z.number().optional() }).optional() },
  check({ rows, more }, say) {
    const count = more?.parts?.length ?? 1;
    if (!rows.length) say('has no rows');
    if (count > SERIES.length) say(`has ${count} parts. Use at most ${SERIES.length} and put the rest into "other"`);
    for (const { props: { label, value } } of rows) {
      const values = [value].flat();
      if (values.length !== count) say(`"${label}" has ${values.length} values for ${count} part${count > 1 ? 's' : ''}`);
      if (values.some(v => v < 0)) say(`"${label}" is below zero, which a bar can't show. Use a Table`);
      if (more?.max != null && sum(values) > more.max) say(`"${label}" is larger than max`);
    }
  },
  draw({ rows, more = {} }) {
    const all = rows.map(({ props }) => ({ label: props.label, values: [props.value].flat() }));
    const top = more.max ?? (Math.max(...all.map(r => sum(r.values))) || 1);
    return chart(more.title, more.parts && legend(more.parts), html`<div class="bars">${all.map(({ label, values }) => html`<div class="bar-row"><span class="bar-name">${label}</span><span class="bar-track">${values.map((v, i) => v > 0 && html`<i class="series-${SERIES[i]}" style="width:${(v / top * 100).toFixed(3)}%" data-tip="${write(v, more.unit)}" data-tip-name="${more.parts ? `${label} · ${more.parts[i]}` : label}"></i>`)}</span><span class="bar-value">${write(sum(values), more.unit)}</span></div>`)}</div>`);
  },
});

const sum = values => values.reduce((a, b) => a + b, 0);

const Line = component('Line', 'One line of Lines. Use null where there is no value.', { props: { name: z.string(), values: z.array(z.number().nullable()) } });

const Lines = component('Lines', 'Change over time. `labels` are the points on the horizontal axis, and each line has one value for each. At most four lines, all in the same unit. The axis starts at zero unless `zoom` is true.', {
  props: { labels: z.array(z.string()), lines: z.array(slot('Line')), more: z.object({ title: z.string().optional(), unit: z.string().optional(), zoom: z.boolean().optional() }).optional() },
  check({ labels, lines }, say) {
    if (labels.length < 2) say('needs at least two labels');
    if (!lines.length) say('has no lines');
    if (lines.length > SERIES.length) say(`has ${lines.length} lines. Show at most ${SERIES.length}, or make several small charts in a Grid`);
    for (const { props: { name, values } } of lines) {
      if (values.length !== labels.length) say(`"${name}" has ${values.length} values for ${labels.length} labels`);
      if (values.every(v => v == null)) say(`"${name}" has no values`);
    }
  },
  draw({ labels, lines, more = {} }) {
    const series = lines.map(l => l.props), values = series.flatMap(s => s.values).filter(v => v != null);
    const ticks = niceTicks(more.zoom ? Math.min(...values) : Math.min(0, ...values), more.zoom ? Math.max(...values) : Math.max(0, ...values));
    const low = ticks[0], high = ticks.at(-1), x = i => i / (labels.length - 1) * 100, y = v => (high - v) / (high - low) * 100;
    const every = Math.ceil(labels.length / 6);
    const axis = ticks.map(t => writeTick(t, more.unit, Math.max(Math.abs(low), high)));
    return chart(more.title, lines.length > 1 && legend(series.map(s => s.name)), html`<div class="lines" data-lines style="--axis:${Math.max(...axis.map(a => a.length)) + 1}ch"><div class="plot" tabindex="0" role="img" aria-label="${series.map(s => `${s.name}: ${s.values.map((v, i) => `${labels[i]} ${v ?? 'no value'}`).join(', ')}`).join('. ')}">
${ticks.map((t, i) => html`<span class="tick${t === 0 ? ' zero' : ''}" style="top:${y(t).toFixed(2)}%"><b>${axis[i]}</b></span>`)}
<svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">${series.map((s, i) => html`<path class="series-${SERIES[i]}" d="${path(s.values, x, y)}"/>`)}</svg>
${series.map((s, i) => s.values.map((v, n) => v != null && (lone(s.values, n) || n === lastOf(s.values)) && html`<i class="dot series-${SERIES[i]}" style="left:${x(n).toFixed(2)}%;top:${y(v).toFixed(2)}%"></i>`))}
<span class="cross" hidden></span></div>
<div class="labels" aria-hidden="true">${labels.map((l, i) => i % every === 0 && html`<span class="${i === 0 ? 'first' : i === labels.length - 1 ? 'last' : ''}" style="left:${x(i).toFixed(2)}%">${l}</span>`)}</div></div>
<details class="numbers"><summary>numbers</summary><div class="wide"><table><thead><tr><th></th>${series.map(s => html`<th class="num">${s.name}</th>`)}</tr></thead><tbody>${labels.map((l, n) => html`<tr><td>${l}</td>${series.map(s => html`<td class="num">${s.values[n] == null ? '–' : write(s.values[n], more.unit)}</td>`)}</tr>`)}</tbody></table></div></details>`);
  },
});

const chart = (title, key, body) => html`<figure class="chart">${title || key ? html`<figcaption>${title ? html`<h3>${title}</h3>` : ''}${key || ''}</figcaption>` : ''}${body}</figure>`;
const lastOf = values => values.findLastIndex(v => v != null);
const lone = (values, i) => values[i - 1] == null && values[i + 1] == null;

function path(values, x, y) {
  let d = '', open = false;
  values.forEach((v, i) => { if (v == null) { open = false; return; } d += `${open ? 'L' : 'M'}${x(i).toFixed(2)},${y(v).toFixed(2)}`; open = true; });
  return d;
}

export function niceTicks(low, high) {
  if (low === high) { low -= Math.abs(low) / 2 || 1; high += Math.abs(high) / 2 || 1; }
  const rough = (high - low) / 4, power = 10 ** Math.floor(Math.log10(rough));
  const step = [1, 2, 2.5, 5, 10].map(m => m * power).find(s => s >= rough * 0.999);
  const first = Math.floor(low / step + 1e-9), last = Math.ceil(high / step - 1e-9);
  return Array.from({ length: last - first + 1 }, (_, i) => Number(((first + i) * step).toPrecision(12)));
}

const cell = () => z.union([z.string(), z.number(), slot('Badge')]);
const NUMBER = /^[−+-]?[$€£]?\d[\d,.]*\s?[a-zA-Z%×µ/]{0,6}$/;

const Table = component('Table', 'Rows to look things up in. Cells are text, numbers or a Badge. The reader can sort every column, and search once there are more than eight rows.', {
  props: { columns: z.array(z.string()), rows: z.array(z.array(cell())), title: z.string().optional() },
  check({ columns, rows }, say) {
    rows.forEach((row, i) => { if (row.length !== columns.length) say(`row ${i + 1} has ${row.length} cells for ${columns.length} columns`); });
  },
  async draw({ columns, rows, title }, page) {
    const numeric = columns.map((_, c) => rows.length > 0 && rows.every(r => typeof r[c] === 'number' || (typeof r[c] === 'string' && NUMBER.test(r[c]))));
    const body = await Promise.all(rows.map(async row => html`<tr>${await Promise.all(row.map(async (value, c) => html`<td class="${numeric[c] ? 'num' : ''}">${await drawCell(value, page)}</td>`))}</tr>`));
    return html`<div class="table" data-table>${title || rows.length > 8 ? html`<header class="bar">${title ? html`<h3>${title}</h3>` : ''}${rows.length > 8 ? html`<input type="search" placeholder="search ${rows.length} rows" aria-label="Search the rows">` : ''}</header>` : ''}
<div class="wide"><table><thead><tr>${columns.map((c, i) => html`<th class="${numeric[i] ? 'num' : ''}" aria-sort="none"><button>${c}</button></th>`)}</tr></thead><tbody>${body}</tbody></table></div></div>`;
  },
});

export const drawCell = (value, page) => (typeof value === 'number' ? write(value) : typeof value === 'string' ? inline(value) : page.draw(value));
export { cell };
export default [Stats, Stat, Bars, Bar, Lines, Line, Table, Badge];
