const ENTITIES = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };

class Markup { constructor(text) { this.text = text; } toString() { return this.text; } }

/** Marks text as finished markup. Only for what this tool wrote itself. */
export const markup = text => new Markup(text);

const show = value => {
  if (value == null || value === false || value === true) return '';
  if (Array.isArray(value)) return value.map(show).join('');
  return value instanceof Markup ? value.text : String(value).replace(/[&<>"']/g, c => ENTITIES[c]);
};

/** html`<p>${text}</p>` escapes every value that isn't markup already. */
export const html = (strings, ...values) => markup(strings.reduce((all, part, i) => all + show(values[i - 1]) + part));
