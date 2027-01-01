/* The words of the page. Strings are HTML. The numbers come from bench.mjs, attack/, time.mjs and time-open.mjs, measured 2027-01-01. */
const link = (url, text) => `<a href="https://github.com/${url}">${text}</a>`;

export const TEXT = {
  title: 'Which layout engine for canvas?',
  names: { elk: 'ELK', dagre: 'dagre' },
  top: `<p><strong>I recommend staying with ELK, with the tuned settings. dagre is the only real alternative: its diagrams are calmer and more compact, but we would maintain twice as much code of our own.</strong></p>
<p class="muted">Switching to dagre later means replacing the engine files behind <code>layout/widths.mjs</code>. That is about 290 more lines of our own, and canvas gets about 1.5 MB smaller. The code for it already works in this test.</p>`,
  captions: { flow: 'Steps with a way back', status: 'A system with a frame' },
  opens: 'The box “model” shows its content. The other boxes should only make room and stay in their order.',
  about: {
    elk: `A library from Kiel University that places boxes and draws the arrows around them. canvas uses it today. ${link('kieler/elkjs', 'kieler/elkjs')}`,
    dagre: `A small library that sorts boxes into rows. Our own code then does the exact places, the arrows and the opening. ${link('dagrejs/dagre', 'dagrejs/dagre')}`,
  },
  facts: {
    elk: [
      ['Our own code', '294 lines'],
      ['File size', '1.5 MB'],
      ['Drawing 6 / 12 / 25 boxes', '0.28 / 0.45 / 1.08 s'],
      ['Who maintains it', 'A group at Kiel University, last release November 2026'],
      ['Licence', 'EPL-2.0 or GPL-3.0'],
      ['Crossing arrows', '17 in 75 drawings'],
      ['Bends per arrow', '1.17'],
      ['Too wide, reader scrolls', '7 of 75 drawings'],
      ['Other boxes move too far when one opens', '26 px on average in the hard test'],
    ],
    dagre: [
      ['Our own code', '582 lines'],
      ['File size', '0.05 MB'],
      ['Drawing 6 / 12 / 25 boxes', '0.13 / 0.18 / 1.78 s'],
      ['Who maintains it', 'Mainly one person, last release December 2026'],
      ['Licence', 'MIT'],
      ['Crossing arrows', '28 in 75 drawings'],
      ['Bends per arrow', '0.90'],
      ['Too wide, reader scrolls', '3 of 75 drawings'],
      ['Other boxes move too far when one opens', '7 px on average in the hard test'],
    ],
  },
  numbers: `75 drawings are 25 diagrams at three widths. Both now pass the hard test without a fault: 360 awkward diagrams, 6,051 drawings, many with a box opened. Before repairs, ELK had 23 faulty drawings; dagre had 47 and failed on 10 more. In 8 of 100 openings ELK’s own “keep the order” mode gives up. Our code then draws the diagram fresh: clean, but the other boxes move about 95 px.</p><p class="muted">Small flaws are not counted as faults. In about 1 of 5 ELK drawings in the hard test a label sits closer to another arrow than to its own. dagre hardly does that, but its frames are more often too big. Without the tuned settings, ELK had 39 crossings and 13 drawings to scroll.</p><p class="muted">
If drawing time ever matters, ${link('openedges/elk-rs', 'a faster build of ELK')} draws 25 boxes in 0.39 s with the same results. It is a 5.8 MB file kept by one person, so I would not start with it.`,
  out: [
    `<strong>${link('mdaines/viz-js', 'Graphviz')}</strong>, the classic diagram program: fewest crossings (9), but we would draw every arrow ourselves. 587 own lines.`,
    `<strong>${link('microsoft/msagljs', 'MSAGL')}</strong>, Microsoft’s diagram library: 38 crossings, and we would have to change parts of it that are not documented. 562 own lines.`,
    `<strong>${link('Aksem/libavoid-js', 'libavoid')}</strong>, which only draws arrows around boxes: still needs ELK for the boxes, and arrows lie on top of each other in 5 of 9 drawings with 25 boxes.`,
    `<strong>${link('tanishq-kumar/stratum', 'Stratum')}</strong>, a new layout library: most crossings (58), one week old, one author.`,
    `<strong><a href="https://www.npmjs.com/package/@statelyai/layout">Stately layout</a></strong>, ELK rewritten in TypeScript: about twice the bends. I only tried it briefly, and its repository page is gone.`,
    '<strong>yFiles and GoJS</strong> are paid and closed, so I did not test them.',
  ],
  untested: [
    'A real iPhone. I only checked drawings at phone width.',
    'Opening a box inside a real canvas page with dagre. The test on this page shows the movement, but is not canvas itself.',
    'Whether people read one better than the other. Agents compared six diagrams at two widths and preferred dagre in 9 of 12.',
    'Windows and Linux. All times are from the Mac mini.',
    'The engines that dropped out did not get the hard test, and each had only one or two rounds of tuning.',
  ],
  question: 'I recommend ELK. <strong>Which engine should it be: stay with ELK, or switch to dagre?</strong>',
};
