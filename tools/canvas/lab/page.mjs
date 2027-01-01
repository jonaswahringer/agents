/* ELKJS=1 node page.mjs page.html    the page to choose by. Diagrams are drawn now by the engines, the words are in page-text.mjs. */
import { readFileSync, writeFileSync } from 'node:fs';
import { all, everything, pairs } from './graphs.mjs';
import * as shape from '../kit/shapes.mjs';
import { html, markup } from '../src/html.mjs';
import { arrange as elk } from './engines/elk.mjs';
import { arrange as dagre } from './engines/dagre.mjs';
import { TEXT } from './page-text.mjs';

const ENGINES = { elk, dagre }, file = path => readFileSync(new URL(path, import.meta.url));
const DRAW = { Box: shape.drawBox, Choice: shape.drawChoice };
const draw = (graph, layouts) => layouts.map(l => { const items = all(graph.items); return html`<svg class="tier ${l.tiers.join(' ')}" viewBox="0 0 ${l.width} ${l.height}" style="max-width:${l.width}px" role="img" aria-label="${graph.name}">
${items.filter(e => e.items).map(e => shape.drawFrame(e.node.props, l.places.get(e.id), e.id))}
${graph.arrows.map(a => { const r = l.routes.get(a.id); return shape.drawArrow({ text: a.text, action: a.action, more: false }, r.points, r.label, a); })}
${items.filter(e => e.items).map(e => shape.drawFrameTitle(e.node.props, l.places.get(e.id)))}
${items.filter(e => !e.items).map(e => DRAW[e.node.typeName](e.node.props, l.places.get(e.id), e.id, l.narrow))}</svg>`; });

const columns = (cells, caption) => html`<div class="two"><h3>${caption}</h3>${cells.map(([name, body]) => html`<figure class="cell"><figcaption>${name}</figcaption>${body}</figure>`)}</div>`;
const row = async (name, caption) => { const g = everything.find(g => g.name === name); return columns(await Promise.all(Object.entries(ENGINES).map(async ([e, arrange]) => [TEXT.names[e], draw(g, await arrange(g, g.direction))])), caption); };

const pair = pairs.find(p => p.name === 'design/model'), states = {};
for (const [e, arrange] of Object.entries(ENGINES)) {
  const before = await arrange(pair.closed, pair.closed.direction), after = await arrange(pair.open, pair.open.direction, { layouts: before, opened: pair.id, graph: pair.closed });
  states[e] = { closed: draw(pair.closed, before), open: draw(pair.open, after) };
}
const stage = Object.entries(states).flatMap(([e, s]) => Object.entries(s).map(([state, svg]) => html`<div class="state" data-engine="${e}" data-state="${state}"${e === 'elk' && state === 'closed' ? '' : markup(' style="visibility:hidden"')}>${svg}</div>`));
const table = e => html`<div class="facts"><h3>${TEXT.names[e]}</h3><p>${markup(TEXT.about[e])}</p><table>${TEXT.facts[e].map(([k, v]) => html`<tr><th scope="row">${k}</th><td>${markup(v)}</td></tr>`)}</table></div>`;

const body = html`<main><header><h1>${TEXT.title}</h1>${markup(TEXT.top)}</header>
<section><h2>The same diagrams, drawn by both</h2>${await row('flow', TEXT.captions.flow)}${await row('status', TEXT.captions.status)}</section>
<section><h2>A box opens</h2><p class="muted">${markup(TEXT.opens)}</p>${columns(Object.keys(ENGINES).map(e => [TEXT.names[e], states[e].closed]), 'Closed')}${columns(Object.keys(ENGINES).map(e => [TEXT.names[e], states[e].open]), 'Open')}
<div class="try"><h3>Try it in full size</h3><div class="chips" role="group" aria-label="Engine">${Object.keys(ENGINES).map(e => html`<button class="chip" data-pick="${e}" aria-pressed="${String(e === 'elk')}">${TEXT.names[e]}</button>`)}<button class="chip go" data-toggle>open “model”</button></div><div class="stage">${stage}</div></div></section>
<section><h2>What decides it</h2><div class="two facts-row">${table('elk')}${table('dagre')}</div><p class="muted">${markup(TEXT.numbers)}</p></section>
<section><h2>What dropped out</h2><ul class="out">${TEXT.out.map(t => html`<li>${markup(t)}</li>`)}</ul></section>
<section><h2>What I couldn't test</h2><ul class="out">${TEXT.untested.map(t => html`<li>${markup(t)}</li>`)}</ul></section>
<section><h2>Your choice</h2><p>${markup(TEXT.question)}</p></section></main>`.text;

writeFileSync(process.argv[2], `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>${TEXT.title}</title><style>
@font-face{font-family:"Canvas Mono";font-weight:100 900;font-display:block;src:url(data:font/woff2;base64,${file('../vendor/mono.woff2').toString('base64')}) format("woff2")}
${file('../page/theme.css')}
${file('../page/canvas.css')}
main{--column:1200px}.embedded main{--column:100%}
section{display:flex;flex-direction:column;gap:20px;padding-top:12px}h1,h2,header p,section>p{text-align:center;text-wrap:balance}header{display:flex;flex-direction:column;gap:10px;align-items:center}header p,section>p{max-width:76ch;margin-inline:auto}
.two{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px 24px;border-top:1px solid var(--hairline);padding-top:16px}.two>h3{grid-column:1/-1;text-align:center;font-weight:400;color:var(--muted)}
.cell{container-type:inline-size;text-align:center}.cell figcaption{font-weight:600;margin-bottom:12px}.node{cursor:default}
.try{display:flex;flex-direction:column;gap:14px;align-items:center;border-top:1px solid var(--hairline);padding-top:20px}.stage{container-type:inline-size;width:100%;display:grid}.state{grid-area:1/1;min-width:0}.go{color:var(--ink);border-color:var(--edge)}
.facts-row{border:0;padding:0}.facts h3{text-align:center}.facts p{color:var(--muted);text-align:center;margin:4px 0 10px;min-height:88px}.facts table{width:100%;border-collapse:collapse}.facts th,.facts td{text-align:left;vertical-align:top;padding:7px 8px 7px 0;border-top:1px solid var(--hairline);font-weight:400}.facts th{color:var(--muted);width:44%}
.out{max-width:84ch;margin:0 auto;padding-left:18px;display:flex;flex-direction:column;gap:8px}.links{font-size:13px}
@media(max-width:560px){.two{grid-template-columns:minmax(0,1fr)}.facts p{min-height:0}}
</style></head><body>${body}<script>
const root=document.documentElement;if(getComputedStyle(root).getPropertyValue('--background').trim())root.classList.add('embedded');
let engine='elk',state='closed';const all=[...document.querySelectorAll('.state')],go=document.querySelector('[data-toggle]');
const shown=()=>all.find(s=>s.dataset.engine===engine&&s.dataset.state===state),seen=s=>[...s.querySelectorAll('.tier')].find(t=>t.getClientRects().length);
function show(move){const old=all.find(s=>s.style.visibility!=='hidden'),now=shown(),was=new Map([...seen(old).querySelectorAll('.node,.frame')].map(n=>[n.dataset.id,n.getBoundingClientRect()]));
all.forEach(s=>s.style.visibility=s===now?'':'hidden');go.textContent=state==='closed'?'open “model”':'close “model”';
if(!move||matchMedia('(prefers-reduced-motion:reduce)').matches)return;const svg=seen(now),scale=svg.getBoundingClientRect().width/svg.viewBox.baseVal.width;
for(const n of svg.querySelectorAll('.node,.frame')){const p=was.get(n.dataset.id),q=n.getBoundingClientRect();n.animate(p&&n.dataset.id!=='model'?[{transform:'translate('+(p.left-q.left)/scale+'px,'+(p.top-q.top)/scale+'px)'},{transform:'none'}]:[{opacity:0},{opacity:1}],{duration:600,easing:'ease-in-out'});}
for(const n of svg.querySelectorAll('.arrow,.frame-title'))n.animate([{opacity:0},{opacity:0,offset:.6},{opacity:1}],{duration:800});}
go.onclick=()=>{state=state==='closed'?'open':'closed';show(true)};
document.querySelectorAll('[data-pick]').forEach(b=>b.onclick=()=>{engine=b.dataset.pick;document.querySelectorAll('[data-pick]').forEach(o=>o.setAttribute('aria-pressed',o===b));show(false)});
</script></body></html>`);
