import { html, markup } from '../drawing/html.mjs';
import { inline, prose } from '../drawing/prose.mjs';
import { component, slot, z } from './define.mjs';

const blocks = () => z.array(slot('Block'));

const Canvas = component('Canvas', 'The whole page, and always the root. `summary` is the answer in one or two sentences. `note` is the small print at the end: where the numbers come from, and when.', {
  props: { title: z.string(), blocks: blocks(), more: z.object({ summary: z.string().optional(), note: z.string().optional() }).optional() },
  check: (props, say) => { if (!props.blocks.length) say('is empty'); },
  draw: async (props, page) => html`<header class="top"><h1>${props.title}</h1>${props.more?.summary ? html`<div class="summary">${prose(props.more.summary)}</div>` : ''}</header>${await page.draw(props.blocks)}${props.more?.note ? html`<footer class="muted">${inline(props.more.note)}</footer>` : ''}`,
});

const Section = component('Section', 'Blocks under a heading.', {
  props: { title: z.string(), blocks: blocks(), text: z.string().optional() },
  draw: async (props, page) => html`<section class="section"><h2>${props.title}</h2>${props.text ? prose(props.text) : ''}${await page.draw(props.blocks)}</section>`,
});

const Panel = component('Panel', 'Blocks inside a border, for a part of a dashboard.', {
  props: { title: z.string(), blocks: blocks(), text: z.string().optional() },
  draw: async (props, page) => html`<section class="panel"><h3>${props.title}</h3>${props.text ? prose(props.text) : ''}${await page.draw(props.blocks)}</section>`,
});

const Grid = component('Grid', 'Blocks next to each other, two or three in a row. They stack on a phone.', {
  props: { blocks: blocks(), columns: z.union([z.literal(2), z.literal(3)]).optional() },
  check: ({ columns }, say) => { if (columns != null && ![2, 3].includes(columns)) say('has 2 or 3 columns'); },
  draw: async (props, page) => html`<div class="grid columns-${props.columns ?? 2}">${(await Promise.all(props.blocks.map(b => page.draw(b)))).map(b => html`<div>${b}</div>`)}</div>`,
});

const Tab = component('Tab', 'One tab of Tabs.', { props: { title: z.string(), blocks: blocks() } });

const Tabs = component('Tabs', 'Views the reader switches between. Use it for alternatives, and never to hide what everyone has to see.', {
  props: { tabs: z.array(slot('Tab')) },
  check: ({ tabs }, say) => { if (tabs.length < 2) say('needs at least two tabs'); },
  async draw({ tabs }, page) {
    const ids = tabs.map(() => page.id());
    return html`<div class="tabs" data-tabs><div role="tablist">${tabs.map((t, i) => html`<button role="tab" id="${ids[i]}-tab" aria-controls="${ids[i]}" aria-selected="${String(i === 0)}"${i ? markup(' tabindex="-1"') : ''}>${t.props.title}</button>`)}</div>
${await Promise.all(tabs.map(async (t, i) => html`<div role="tabpanel" id="${ids[i]}" aria-labelledby="${ids[i]}-tab"${i ? markup(' hidden') : ''}>${await page.draw(t.props.blocks)}</div>`))}</div>`;
  },
});

const Text = component('Text', 'Short text. Knows **bold**, `code`, [links](https://…), paragraphs split by \\n\\n, and lists with lines that start with "- ".', {
  props: { text: z.string() }, draw: ({ text }, page) => html`<div class="text">${prose(text)}</div>`,
});

const Callout = component('Callout', 'One thing the reader must not miss.', {
  props: { tone: z.enum(['info', 'good', 'warning', 'bad']), title: z.string(), text: z.string().optional() },
  draw: ({ tone, title, text }, page) => html`<aside class="callout tone-${tone}"><b>${title}</b>${text ? prose(text) : ''}</aside>`,
});

export const page = [Canvas, Section, Panel, Grid, Tabs, Tab];
export const text = [Text, Callout];
