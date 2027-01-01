/* Makes a canvas page explorable. Everything it shows is already in the page, and text only moves as text.
   It finds its way by the markers that markers.mjs explains. */
(() => {
  const all = (selector, from = document) => [...from.querySelectorAll(selector)];
  const root = document.documentElement;
  // T3 Code hands its colours to pages it shows in a thread.
  if (getComputedStyle(root).getPropertyValue('--background').trim()) root.classList.add('embedded');

  all('[data-diagram]').forEach(explore);
  all('[data-table]').forEach(table);
  all('[data-tabs]').forEach(tabs);
  tooltips();

  /** A diagram has a view for each box that is open. They share the cards, and only one of them shows. */
  function explore(diagram) {
    const views = all('.view', diagram).map(view => explorable(diagram, view, go)), current = () => views.find(v => !v.view.hidden);
    diagram.addEventListener('click', event => current().click(event));
    diagram.addEventListener('keydown', event => current().press(event));
    /** Shows the view in which a box is open. `shut` is for the box that closes again. */
    function go(id, shut) {
      const now = current(), next = views.find(v => v.view.dataset.view === id);
      if (!next || next === now) return;
      const before = now.leave();
      next.enter(before);
      const box = shut ?? next.open().at(-1);
      if (before.places.has(box)) next.keep(box, before.places.get(box));
      next.slide(before.places);
      if (before.focused) next.focus(box);
    }
  }

  function explorable(diagram, view, go) {
    const card = diagram.querySelector('.details'), pan = view.querySelector('.pan');
    let picked = null, trace = null, spot = null;
    const parts = id => all(`[data-id="${id}"]`, view);
    const arrows = all('.pan .arrow', view);
    const shown = () => all('.tier', pan).find(svg => svg.getClientRects().length);

    /** Lights up arrows with both of their ends, and dims everything else. */
    function light(ids, nodes = []) {
      all('.on', view).forEach(e => e.classList.remove('on'));
      const on = new Set(nodes);
      arrows.filter(a => ids.has(a.dataset.id)).forEach(a => { a.classList.add('on'); on.add(a.dataset.from).add(a.dataset.to); });
      on.forEach(id => parts(id).forEach(p => p.classList.add('on')));
      all('.tier', view).forEach(svg => svg.classList.toggle('dim', on.size > 0));
    }
    const around = id => light(new Set(arrows.filter(a => [a.dataset.id, a.dataset.from, a.dataset.to].includes(id)).map(a => a.dataset.id)), parts(id)[0]?.matches('.arrow') ? [] : [id]);

    /** What shows when nothing is pointed at: the picked part, else the chosen path. An open box shows its connections already. */
    function rest() {
      if (picked && !open().includes(picked)) around(picked);
      else if (trace) light(new Set(trace));
      else light(new Set());
    }
    function pick(id, event) {
      picked = id === picked ? null : id;
      // An arrow is long, so remember where on the diagram it was clicked. Shares of its size survive zooming and moving.
      const svg = shown(), size = svg?.getBoundingClientRect();
      spot = picked && event?.target.closest('.arrow') ? { svg, x: (event.clientX - size.left) / size.width, y: (event.clientY - size.top) / size.height } : null;
      all('.node, .frame', view).forEach(n => n.classList.toggle('picked', n.dataset.id === picked));
      all('.detail', diagram).forEach(d => { d.hidden = d.dataset.for !== picked; });
      const open = view.querySelector(`.opened[data-id="${picked}"]`);
      all('.detail:not([hidden]) [data-go]', diagram).forEach(b => { b.hidden = b.matches('[data-shut]') !== Boolean(open); });
      place();
      rest();
    }
    /** Puts the details where the reader just clicked: to the right of the diagram if there is room, else below the part. */
    function place() {
      if (!card || view.hidden) return;
      const svg = shown(), part = picked && svg && all(`.node[data-id="${picked}"], .arrow[data-id="${picked}"]`, svg)[0];
      card.classList.toggle('placed', Boolean(part));
      card.style.cssText = diagram.style.minHeight = '';
      if (!part) return;
      const frame = diagram.getBoundingClientRect(), drawing = svg.getBoundingClientRect(), visible = pan.getBoundingClientRect();
      const point = spot?.svg === svg && new DOMRect(drawing.left + spot.x * drawing.width, drawing.top + spot.y * drawing.height);
      const at = point || (part.querySelector('.label') ?? part).getBoundingClientRect();
      const right = drawing.right - frame.left + 20, room = frame.width - right;
      const beside = room >= 320, width = Math.min(beside ? room : frame.width, 440);
      const left = beside ? right : Math.max(0, Math.min((at.left + at.right - width) / 2 - frame.left, frame.width - width));
      const top = (beside ? at.top : at.bottom + 8) - frame.top;
      // Moving the diagram can take the part out of sight, and the card goes with it.
      const seen = at.right > visible.left && at.left < visible.right && at.bottom > visible.top && at.top < visible.bottom;
      card.style.cssText = `left:${left}px;top:${top}px;width:${width}px${seen ? '' : ';visibility:hidden'}`;
      // The page grows with the card, because a frame around it cuts off what sticks out.
      if (seen) diagram.style.minHeight = `${top + card.offsetHeight + 8}px`;
    }
    function follow(button) {
      const chosen = button && button.getAttribute('aria-pressed') !== 'true' ? button : null;
      if (picked) pick(picked);
      all('[data-trace]', view).forEach(b => b.setAttribute('aria-pressed', String(b === chosen)));
      all('.steps', view).forEach(s => { s.hidden = s.dataset.steps !== chosen?.dataset.trace; });
      trace = chosen && all(`[data-steps="${chosen.dataset.trace}"] li`, view).map(li => li.dataset.step);
      arrows.forEach(a => {
        const number = a.querySelector('.number'), at = trace?.flatMap((id, i) => (id === a.dataset.id ? i + 1 : [])) ?? [];
        number?.toggleAttribute('hidden', !at.length);
        if (!at.length) return;
        const text = at.join(','), width = text.length * 7 + 9;
        number.querySelector('text').textContent = text;
        number.querySelector('rect').setAttribute('x', -width / 2);
        number.querySelector('rect').setAttribute('width', width);
      });
      rest();
    }

    /** The boxes that are open here, from the outside in. */
    const open = () => all('.opened', shown() ?? view).map(box => box.dataset.id);
    /** Goes back to the view in which the box was still closed, with what is around it open. */
    function shut(box) {
      const chain = open(), outer = chain[chain.indexOf(box) - 1];
      go((outer ? view.querySelector(`.node[data-id="${outer}"] [data-go]`).dataset.go : diagram.querySelector('.view').dataset.view), box);
    }

    const chosenPath = () => view.querySelector('[data-trace][aria-pressed="true"]');
    const places = () => new Map(all('.frame, .node:not(.head)', shown() ?? view).map(part => [part.dataset.id, part.querySelector('rect, polygon').getBoundingClientRect()]));
    function leave() {
      const before = { places: places(), path: chosenPath()?.textContent, level, focused: diagram.contains(document.activeElement) && document.activeElement.matches(':focus-visible') };
      if (picked) pick(picked);
      if (chosenPath()) follow(chosenPath());
      view.hidden = true;
      return before;
    }
    /** Goes on with what the reader had chosen: the path and the size. */
    function enter(before) {
      view.hidden = false;
      const path = all('[data-trace]', view).find(b => b.textContent === before.path);
      if (path) follow(path);
      if (level !== before.level) resize(before.level);
    }
    /** Lets every part move here from where it was, so that the reader doesn't lose it. */
    function slide(before) {
      const svg = shown();
      if (!svg || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
      const timing = { duration: 320, easing: 'cubic-bezier(.3,0,.1,1)' }, scale = svg.getBoundingClientRect().width / svg.viewBox.baseVal.width, now = places();
      const appear = element => element.animate({ opacity: [0, 0, 1] }, { duration: 420, easing: 'ease-out' });
      all('.node, .frame, .arrow, .frame-title', svg).forEach(part => {
        const { id } = part.dataset, from = before.get(id), to = now.get(id);
        if (!from || !to) return appear(part);
        const by = `translate(${(from.left - to.left) / scale}px,${(from.top - to.top) / scale}px)`;
        part.animate({ transform: [by, 'none'] }, timing);
        if (part.matches('.frame')) part.querySelector('rect').animate({ width: [`${from.width / scale}px`, `${to.width / scale}px`], height: [`${from.height / scale}px`, `${to.height / scale}px`] }, timing);
      });
    }
    /** The box stays where the reader clicked it, and everything else moves around it. */
    function keep(box, { left, top }) {
      const now = places().get(box);
      if (!now) return;
      pan.scrollBy({ left: now.left - left, top: now.top - top, behavior: 'instant' });
      scrollBy({ top: places().get(box).top - top, behavior: 'instant' });
    }
    const focus = id => all(`.node[data-id="${id}"]`, shown() ?? view)[0]?.focus({ preventScroll: true });

    view.addEventListener('pointerover', event => {
      if (event.pointerType === 'touch') return;
      const step = event.target.closest('[data-step]'), part = event.target.closest('.node:not(.head), .arrow');
      if (step) light(new Set([step.dataset.step]));
      else if (part) around(part.dataset.id);
      else rest();
    });
    view.addEventListener('pointerleave', rest);
    view.addEventListener('focusin', event => {
      const step = event.target.closest('[data-step]'), part = event.target.closest('.node:not(.head), .arrow');
      if (!event.target.matches(':focus-visible')) return;
      if (step) light(new Set([step.dataset.step]));
      else if (part) around(part.dataset.id);
    });
    view.addEventListener('focusout', rest);
    function click(event) {
      if (pan.moved) return;
      const button = event.target.closest('button, [data-go]'), part = event.target.closest('.node, .arrow.more');
      if (button?.matches('[data-close]')) pick(picked);
      else if (button?.matches('[data-shut]')) shut(button.closest('.node')?.dataset.id ?? picked);
      else if (button?.dataset.go) go(button.dataset.go);
      else if (button?.dataset.trace) follow(button);
      else if (button?.dataset.zoom) zoom(Number(button.dataset.zoom));
      else if (part) pick(part.dataset.id, event);
      else if (picked && event.target.closest('.pan')) pick(picked);
    }
    function press(event) {
      const part = event.target.closest('.node, .arrow.more');
      if (part && ['Enter', ' '].includes(event.key)) {
        event.preventDefault();
        pick(part.dataset.id);
        if (picked) all('.detail:not([hidden]) :is(button, a)', card).find(b => !b.hidden)?.focus({ preventScroll: true });
      }
      if (event.key !== 'Escape') return;
      if (picked) { const id = picked; pick(picked); focus(id); } else if (trace) follow(null);
      else if (open().length) shut(open().at(-1));
    }

    let level = 0;
    const steps = [0, 1, 1.5, 2.25];
    function zoom(by) {
      const svg = shown();
      if (!svg) return;
      const full = Number(svg.dataset.width), fits = svg.getBoundingClientRect().width >= full - 1;
      // At full size already, so the first step would change nothing.
      let next = Math.min(steps.length - 1, Math.max(0, level + by));
      if (steps[next] === 1 && fits && by > 0 && level === 0) next++;
      if (steps[next] === 1 && by < 0 && full <= pan.clientWidth) next = 0;
      resize(next);
    }
    function resize(next) {
      const middle = { x: (pan.scrollLeft + pan.clientWidth / 2) / pan.scrollWidth, y: (pan.scrollTop + pan.clientHeight / 2) / pan.scrollHeight };
      // The frame keeps its height, so that the page does not jump.
      if (level === 0 && next > 0) pan.style.height = `${Math.max(pan.clientHeight, Math.min(360, pan.clientHeight * steps[next]))}px`;
      level = next;
      if (!level) pan.style.height = '';
      all('.tier', pan).forEach(s => {
        const size = `${Number(s.dataset.width) * steps[level]}px`;
        s.style.maxWidth = level ? 'none' : `${s.dataset.width}px`;
        s.style.width = level ? size : '';
      });
      pan.scrollTo(middle.x * pan.scrollWidth - pan.clientWidth / 2, middle.y * pan.scrollHeight - pan.clientHeight / 2);
      buttons();
      place();
    }
    function buttons() {
      const [out, into] = all('[data-zoom]', view);
      out.disabled = level === 0;
      into.disabled = level === steps.length - 1;
      pan.classList.toggle('grab', pan.scrollWidth > pan.clientWidth + 1 || pan.scrollHeight > pan.clientHeight + 1);
    }
    new ResizeObserver(() => { buttons(); place(); }).observe(pan);
    pan.addEventListener('scroll', place);

    // Dragging with a mouse moves the diagram. Touch scrolls by itself.
    pan.addEventListener('pointerdown', event => {
      pan.moved = false;
      if (event.pointerType !== 'mouse' || event.button || !pan.classList.contains('grab')) return;
      const start = { x: event.clientX + pan.scrollLeft, y: event.clientY + pan.scrollTop, cx: event.clientX, cy: event.clientY };
      const move = e => {
        if (!pan.moved && Math.hypot(e.clientX - start.cx, e.clientY - start.cy) < 5) return;
        pan.moved = true;
        pan.classList.add('grabbing');
        pan.scrollTo(start.x - e.clientX, start.y - e.clientY);
      };
      const stop = () => {
        pan.classList.remove('grabbing');
        removeEventListener('pointermove', move);
        // The click that ends a drag comes right after this.
        setTimeout(() => { pan.moved = false; });
      };
      addEventListener('pointermove', move);
      addEventListener('pointerup', stop, { once: true });
      addEventListener('pointercancel', stop, { once: true });
    });

    return { view, click, press, open, places, leave, enter, keep, slide, focus };
  }

  function table(box) {
    const body = box.querySelector('tbody'), rows = [...body.rows], heads = all('th', box);
    const valueOf = (row, i) => row.cells[i].textContent.trim();
    const numberOf = text => parseFloat(text.replace('−', '-').replace(/[^\d.-]/g, ''));
    heads.forEach((head, i) => head.querySelector('button').addEventListener('click', () => {
      const down = head.getAttribute('aria-sort') === 'ascending', numeric = head.classList.contains('num');
      heads.forEach(h => h.setAttribute('aria-sort', 'none'));
      head.setAttribute('aria-sort', down ? 'descending' : 'ascending');
      const sorted = [...rows].sort((a, b) => (numeric ? numberOf(valueOf(a, i)) - numberOf(valueOf(b, i)) : valueOf(a, i).localeCompare(valueOf(b, i), undefined, { numeric: true })));
      body.append(...(down ? sorted.reverse() : sorted));
    }));
    box.querySelector('input')?.addEventListener('input', event => {
      const words = event.target.value.toLowerCase().split(/\s+/).filter(Boolean);
      rows.forEach(row => { const text = row.textContent.toLowerCase(); row.hidden = !words.every(w => text.includes(w)); });
    });
  }

  function tabs(box) {
    // Only this set: a tab can hold tabs of its own.
    const list = [...box.firstElementChild.children];
    const show = tab => list.forEach(t => {
      t.setAttribute('aria-selected', String(t === tab));
      t.tabIndex = t === tab ? 0 : -1;
      document.getElementById(t.getAttribute('aria-controls')).hidden = t !== tab;
    });
    list.forEach((tab, i) => {
      tab.addEventListener('click', () => show(tab));
      tab.addEventListener('keydown', event => {
        const to = { ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: list.length - 1 }[event.key];
        if (to === undefined) return;
        event.preventDefault();
        const next = list[(to + list.length) % list.length];
        show(next);
        next.focus();
      });
    });
  }

  function tooltips() {
    const tip = document.createElement('div');
    tip.className = 'tip';
    tip.hidden = true;
    document.body.append(tip);
    const row = (value, name, series) => {
      const line = document.createElement('div');
      if (series) { const key = document.createElement('i'); key.className = series; line.append(key); }
      const strong = document.createElement('b'), label = document.createElement('span');
      strong.textContent = value;
      label.textContent = name;
      line.append(strong, label);
      return line;
    };
    const show = (x, y, rows) => {
      tip.replaceChildren(...rows);
      tip.hidden = false;
      const { width, height } = tip.getBoundingClientRect();
      const left = x + 14 + width > root.clientWidth ? x - width - 14 : x + 14;
      tip.style.left = `${Math.max(4, left) + scrollX}px`;
      tip.style.top = `${Math.max(4, y - height - 10) + scrollY}px`;
    };
    const hide = () => { tip.hidden = true; };

    document.addEventListener('pointerover', event => { if (!event.target.closest?.('[data-tip], .plot')) hide(); });
    all('[data-tip]').forEach(bar => {
      bar.addEventListener('pointermove', e => show(e.clientX, e.clientY, [row(bar.dataset.tip, bar.dataset.tipName)]));
      bar.addEventListener('pointerleave', hide);
    });
    all('[data-lines]').forEach(box => {
      const plot = box.querySelector('.plot'), cross = box.querySelector('.cross');
      const [head, ...body] = [...box.parentElement.querySelector('.numbers table').rows].map(r => [...r.cells].map(c => c.textContent));
      const series = all('path', plot).map(p => p.getAttribute('class'));
      let at = body.length - 1;
      const point = (index, y) => {
        at = Math.min(body.length - 1, Math.max(0, index));
        const area = plot.getBoundingClientRect(), x = at / (body.length - 1);
        cross.hidden = false;
        cross.style.left = `${x * 100}%`;
        show(area.left + x * area.width, y ?? area.top + 40, [row('', body[at][0]), ...body[at].slice(1).map((v, i) => row(v, head[i + 1], series[i]))]);
      };
      const leave = () => { cross.hidden = true; hide(); };
      plot.addEventListener('pointermove', e => { const area = plot.getBoundingClientRect(); point(Math.round((e.clientX - area.left) / area.width * (body.length - 1)), e.clientY); });
      plot.addEventListener('pointerleave', leave);
      plot.addEventListener('focus', () => { if (plot.matches(':focus-visible')) point(at); });
      plot.addEventListener('blur', leave);
      plot.addEventListener('keydown', e => {
        const by = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
        if (by) { e.preventDefault(); point(at + by); }
      });
    });
  }
})();
