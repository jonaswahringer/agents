import { page, text } from './content.mjs';
import diagram from './diagram.mjs';
import numbers from './numbers.mjs';
import plans from './plans.mjs';
import sequence from './sequence.mjs';

/** The kit, in the order the guide explains it. */
export const CHAPTERS = [
  { title: 'Page', components: page },
  { title: 'Architecture and flows', components: [...diagram, ...sequence] },
  { title: 'Dashboards', components: numbers },
  { title: 'Plans and comparisons', components: plans },
  { title: 'Text', components: text },
];

export const COMPONENTS = CHAPTERS.flatMap(c => c.components);
export const ROOT = 'Canvas';
