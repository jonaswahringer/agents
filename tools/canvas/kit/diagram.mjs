import { drawDiagram } from '../drawing/diagram.mjs';
import { ACTIONS, KINDS, MARKS } from '../drawing/shapes.mjs';
import { systemOf } from '../model/system.mjs';
import { component, slot, z } from './define.mjs';

const source = z.union([z.string(), z.array(z.string())]).optional();
const checkSources = ({ more }, say, find) => {
  for (const s of [more?.source].flat().filter(s => s != null)) { try { find(s); } catch (error) { say(error.message); } }
};
/** Components are told apart by their name in the text, so the same box can be used in many places. */
const keyOf = node => node.statementId;

const Box = component('Box', 'A thing in a diagram. `kind` is the word above the title and sets its colour, so pick the most exact one: an agent is not a model, and a page is `web`, not `app`. If none is exact, take the closest and write the right word in `type`. `note` is one short line, such as its technology. The reader opens `text`, `source` and `inside` with a click. `inside` is a diagram of what the box is made of. It opens in place, and everything around the box stays. So list what the box talks to in there too, under the same name, and draw the arrows to it: nothing is drawn twice, and the arrows then lead to the part inside that they are about.', {
  props: {
    title: z.string(), kind: z.enum(KINDS), note: z.string().optional(),
    more: z.object({
      type: z.string().optional(), outside: z.boolean().optional(), mark: z.enum(Object.keys(MARKS)).optional(),
      text: z.string().optional(), source, inside: slot('Diagram').optional(),
    }).optional(),
  },
  check: checkSources,
});

const Choice = component('Choice', 'A question where a flow splits. Label its arrows with the answers.', { props: { question: z.string() } });

const Frame = component('Frame', 'A border around things that belong together, such as one machine or one system. Frames can hold frames.', {
  props: { title: z.string(), items: z.array(slot('Item')) },
  check: ({ title, items }, say) => { if (!items.length) say(`"${title}" is empty`); },
});

const Arrow = component('Arrow', `A connection, from the one that acts. \`label\` is one to three words, such as "places order". \`action\` sets how the arrow looks, and is needed unless it leads to or from a step or a Choice: ${Object.entries(ACTIONS).map(([name, { means }]) => `${name} = ${means}`).join('; ')}. asks and reads already show that something comes back, so don't draw a second arrow for the answer. Without a label the action is shown.`, {
  props: { from: slot('Item'), to: slot('Item'), label: z.string().optional(), action: z.enum(Object.keys(ACTIONS)).optional(), more: z.object({ text: z.string().optional(), source }).optional() },
  check: checkSources,
});

const Trace = component('Trace', 'One path through a diagram that the reader can follow step by step, such as "a user signs in". Define its arrows by name and use the same names here, in order.', {
  props: { title: z.string(), steps: z.array(slot('Arrow')) },
});

const Diagram = component('Diagram', 'Boxes and arrows. They are placed automatically, in the order you list them. Keep it under 12 boxes: put the detail of a box into its `inside` diagram.', {
  props: {
    items: z.array(slot('Item')), arrows: z.array(slot('Arrow')),
    more: z.object({ title: z.string().optional(), direction: z.enum(['right', 'down']).optional(), traces: z.array(slot('Trace')).optional() }).optional(),
  },
  check({ items, arrows, more }, say) {
    if (!items.length) say('has no items');
    const known = new Set();
    (function walk(list) {
      for (const item of list) {
        const key = keyOf(item);
        if (key && known.has(key)) say(`"${key}" is in it twice`);
        known.add(key);
        if (item.typeName === 'Frame') walk(item.props.items);
      }
    })(items);
    for (const arrow of arrows) {
      for (const end of [arrow.props.from, arrow.props.to]) {
        const key = keyOf(end);
        if (!key) say(`an arrow points to a ${end.typeName} without a name. Define it in its own line first`);
        else if (!known.has(key)) say(`an arrow uses "${key}", which is not in the items`);
      }
    }
    for (const { props: { from, to, action } } of arrows) {
      const inFlow = [from, to].some(end => end.typeName === 'Choice' || end.props.kind === 'step');
      if (!action && !inFlow) say(`the arrow from "${from.props.title}" to "${to.props.title}" needs an action: ${Object.keys(ACTIONS).join(', ')}`);
    }
    const drawn = new Set(arrows.map(keyOf));
    for (const { props: { title, steps } } of more?.traces ?? []) {
      if (!steps.length) say(`trace "${title}" has no steps`);
      if (steps.some(s => !keyOf(s) || !drawn.has(keyOf(s)))) say(`trace "${title}" has to use arrows of this diagram by name`);
    }
  },
  draw: (props, page) => drawDiagram(systemOf(props, page.id), page.find),
});

export default [Diagram, Box, Choice, Frame, Arrow, Trace];
