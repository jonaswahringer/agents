import { createLibrary, createParser } from '../vendor/deps.mjs';
import { allowedIn } from '../kit/define.mjs';
import { COMPONENTS, ROOT } from '../kit/index.mjs';

export const library = createLibrary({ components: COMPONENTS.map(c => c.definition), root: ROOT });
const parser = createParser(library.toJSONSchema(), ROOT);
const kit = new Map(COMPONENTS.map(c => [c.name, c]));

export const isElement = value => value?.type === 'element' && typeof value.typeName === 'string';

/**
 * Takes out comments, which start with # or // and end with their line, and the ``` around a code block.
 * The lines stay, so that problems are found where they are.
 */
export const withoutComments = text => text.replace(/("(?:\\[^]|[^"\\])*"?)|^[^\S\r\n]*```[^\r\n]*|[^\S\r\n]*(?:#|\/\/)[^\r\n]*/gm, (all, quoted) => quoted ?? '');

/** Reads canvas text. Returns the tree to draw and every problem, with its line. */
export function read(text, find) {
  const source = withoutComments(text).replace(/\r\n?/g, '\n');
  const problems = new Map();
  const say = (line, message) => problems.set(`${line} ${message}`, { line, message });
  const lines = findStatements(source, say);
  const lineOf = name => lines.get(name) ?? 1;
  if (!lines.has('root')) say(1, `Nothing to draw: start with root = ${ROOT}("Title", [...])`);

  const { root, meta } = parser.parse(source), circle = meta.unresolved.some(name => lines.has(name));
  // What contains itself is missing from the tree. That is no second problem.
  for (const e of meta.errors) if (e.code !== 'no-root' && !(circle && e.message.includes('cannot be null'))) say(lineOf(e.statementId), e.component && !e.message.includes(e.component) ? `${e.component}: ${e.message}` : e.message);
  for (const name of new Set(meta.unresolved)) {
    say(usedAt(source, name, lines), lines.has(name) ? `"${name}" contains itself. An arrow inside a box can point at what stands around that box by its name in quotes: Arrow(part, "${name}", ...)` : `"${name}" is used but never defined`);
  }
  for (const name of meta.orphaned) say(lineOf(name), `"${name}" is defined but never used`);
  if (root) {
    if (root.typeName !== ROOT) say(lineOf('root'), `root has to be a ${ROOT}, not a ${root.typeName}`);
    checkElement(root, lineOf('root'), new Set(), new Map());
  }
  return { root, problems: [...problems.values()].sort((a, b) => a.line - b.line) };

  function checkElement(node, line, seen, outside) {
    // A component that is used twice appears twice in the tree, so look at each one once.
    if (node.statementId) { if (seen.has(node.statementId)) return; seen.add(node.statementId); line = lineOf(node.statementId); }
    const part = kit.get(node.typeName);
    if (!part) return;
    const around = new Map(outside);
    // Names and checks can stumble over something that is missing. That is reported already, here or where it is defined.
    let stumble;
    const attempt = look => { try { return look(); } catch (error) { stumble ??= error; } };
    for (const [name, inner] of attempt(() => part.names?.(node.props)) ?? []) around.set(name, inner);
    around.delete(node.statementId);
    for (const [name, schema] of Object.entries(part.props)) checkValue(node.props[name], schema, node.typeName, line, seen, around);
    attempt(() => part.check?.(node.props, message => say(line, `${node.typeName}: ${message}`), find, outside));
    if (stumble && !problems.size) throw stumble;
  }

  /** Looks for what the parser lets through: components in the wrong place, and options that don't exist. */
  function checkValue(value, schema, where, line, seen, around) {
    if (value == null) return;
    const { type, innerType, element, options, shape } = schema.def, allowed = allowedIn(schema);
    if (allowed && !(isElement(value) ? allowed.includes(value.typeName) : options?.some(o => o.def.type === typeof value))) {
      say(line, `${where} takes ${allowed.length > 1 ? `one of ${allowed.join(', ')}` : allowed[0]}, not ${isElement(value) ? value.typeName : JSON.stringify(value)}`);
    }
    if (isElement(value)) checkElement(value, line, seen, around);
    else if (innerType) checkValue(value, innerType, where, line, seen, around);
    else if (type === 'union') {
      // Plain values were checked by the parser.
      const fitting = typeof value === 'object' && options.find(o => o.def.type === (Array.isArray(value) ? 'array' : 'object'));
      if (fitting) checkValue(value, fitting, where, line, seen, around);
    } else if (type === 'array' && Array.isArray(value)) {
      if (element.def.type !== 'nullable' && value.includes(null)) say(line, `${where}: null can't be in a list`);
      value.forEach(v => checkValue(v, element, where, line, seen, around));
    }
    else if (type === 'object' && typeof value === 'object') {
      for (const [key, v] of Object.entries(value)) {
        if (shape[key]) checkValue(v, shape[key], where, line, seen, around);
        else say(line, `${where} has no option "${key}". It has ${Object.keys(shape).join(', ')}`);
      }
    }
  }
}

/** Finds `name = …` statements, which can span lines. Reports what the parser would skip silently. */
function findStatements(source, say) {
  const found = new Map();
  let line = 1, start = 1, depth = 0, quoted = false, escaped = false, text = '';
  const end = () => {
    const statement = text.trim();
    text = '';
    if (!statement) return;
    const name = /^([a-z_$][\w$]*)\s*=(?!=)/i.exec(statement)?.[1];
    if (!name) say(start, `Not a statement: ${statement.slice(0, 40)}. Write name = Component(...)`);
    else if (found.has(name)) say(start, `"${name}" is already defined in line ${found.get(name)}`);
    else found.set(name, start);
  };
  for (const c of source) {
    if (c === '\n') {
      line++;
      if (!depth && !quoted) { end(); start = line; continue; }
    }
    if (!text.trim() && c.trim()) start = line;
    text += c;
    if (quoted) {
      if (escaped) escaped = false;
      else if (c === '\\') escaped = true;
      else if (c === '"') quoted = false;
    } else if (c === '"') quoted = true;
    else if ('([{'.includes(c)) depth++;
    else if (')]}'.includes(c)) depth--;
  }
  if (depth > 0 || quoted) say(start, `A ${quoted ? 'quote' : 'bracket'} is never closed`);
  end();
  return found;
}

function usedAt(source, name, lines) {
  const plain = source.replace(/"(?:\\.|[^"\\])*"/g, quoted => quoted.replace(/[^\n]/g, ' ')).split('\n');
  const word = new RegExp(`(?<![\\w$])${name.replace(/\$/g, '\\$')}(?![\\w$])(?!\\s*=)`);
  const at = plain.findIndex(text => word.test(text));
  return at < 0 ? lines.get(name) ?? 1 : at + 1;
}
