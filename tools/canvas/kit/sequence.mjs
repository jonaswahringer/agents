import { drawSequence } from '../drawing/diagram.mjs';
import { conversationOf } from '../model/system.mjs';
import { component, slot, z } from './define.mjs';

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
  draw: (props, page) => drawSequence(conversationOf(props, page.id)),
});

export default [Sequence, Message];
