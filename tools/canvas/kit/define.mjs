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

/** The components a slot takes, or undefined if the schema is no slot. Another kind of value can be allowed next to them. */
export const allowedIn = schema => (slots.has(schema) ? GROUPS[slots.get(schema)] ?? [slots.get(schema)] : schema.def.options?.map(allowedIn).find(Boolean));

/**
 * One component: what an agent can write, and how it is drawn.
 * props   zod schemas in the order of the arguments
 * check   (props, say, find, around) reports what a schema can't express; `find` looks up a place in code
 * names   (props) what the components inside this one can point at, as a Map from name to node. They get it as `around`
 * draw    (props, page, node) returns markup; `page.draw` draws the children
 */
export const component = (name, description, { props, check, names, draw }) => ({
  name, props, check, names, draw, definition: defineComponent({ name, description, props: z.object(props), component: null }),
});
