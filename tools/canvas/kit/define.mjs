import { defineComponent, tagSchemaId, z } from '../vendor/deps.mjs';

export { z };

/** Names that stand for several components, so that signatures stay short. */
export const GROUPS = {
  Item: ['Box', 'Choice', 'Frame'],
  Block: ['Diagram', 'Sequence', 'Stats', 'Bars', 'Lines', 'Table', 'Timeline', 'Board', 'Compare',
    'Text', 'Callout', 'Section', 'Panel', 'Grid', 'Tabs'],
};

const slots = new WeakMap();

/**
 * A slot for a component, or for one of a group. Names instead of imports, because components contain each other.
 * Make a new one for every prop: a shared one becomes a reference that leads nowhere.
 */
export const slot = name => {
  const schema = z.any();
  tagSchemaId(schema, name);
  slots.set(schema, name);
  return schema;
};

/** The components a slot takes, or undefined if the schema is no slot. */
export const allowedIn = schema => (slots.has(schema) ? GROUPS[slots.get(schema)] ?? [slots.get(schema)] : undefined);

/**
 * One component: what an agent can write, and how it is drawn.
 * props   zod schemas in the order of the arguments
 * check   (props, say, find) reports what a schema can't express; `find` looks up a place in code
 * draw    (props, page, node) returns markup; `page.draw` draws the children
 */
export const component = (name, description, { props, check, draw }) => ({
  name, props, check, draw, definition: defineComponent({ name, description, props: z.object(props), component: null }),
});
