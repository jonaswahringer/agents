import { readFileSync, writeFileSync } from 'node:fs';
import { basename, dirname, extname, join, resolve } from 'node:path';
import { parseArgs } from 'node:util';

const USAGE = `usage: canvas guide
       canvas check <file.canvas> [--repo folder]
       canvas draw <file.canvas> [-o page.html] [--repo folder] [--open "box title"]
       canvas text <page.html>

guide  prints how to write canvas text, with every component
check  lists the problems of a file
draw   turns a file into one HTML page that works offline
       --open  a box that is open at first, to look at it or to show it that way
       --repo  the folder that sources such as "src/api.ts:10-30" are in. Without it: the current folder
text   prints the text a page was drawn from, to change it and draw it again`;

/** Threads in T3 Code and the report store comms both stop here. */
const LARGEST = 512000;

function fail(message, code = 1) { console.error(message); process.exit(code); }

let options, positionals;
try {
  ({ values: options, positionals } = parseArgs({ allowPositionals: true, options: { out: { type: 'string', short: 'o' }, repo: { type: 'string', default: '.' }, open: { type: 'string' }, help: { type: 'boolean', short: 'h' } } }));
} catch (error) { fail(`${error.message}\n${USAGE}`, 2); }

const [command, file, ...others] = positionals;
if (options.help || command === 'help') console.log(USAGE);
else if (command === 'guide' && !file) {
  const { guide } = await import('./language/guide.mjs');
  process.stdout.write(guide());
} else if (['check', 'draw'].includes(command) && file && !others.length) await make(command, file);
else if (command === 'text' && file && !others.length) await printText(file);
else fail(USAGE, 2);

function open(file) {
  let bytes;
  try { bytes = readFileSync(file); } catch (error) { fail(`${file}: ${error.code === 'ENOENT' ? 'no such file' : error.message}`); }
  // Anything else would be changed without a word, and the page would carry the changed text.
  try { return new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(bytes); } catch { fail(`${file} is not UTF-8 text. Save it as UTF-8 first`); }
}

async function printText(file) {
  const { extract } = await import('./page/embed.mjs');
  const text = extract(open(file));
  if (text === null) fail(`${file} has no canvas text that can be read. Pages drawn before canvas kept it have none`);
  process.stdout.write(text);
}

async function make(command, file) {
  const text = open(file);
  const { read, withoutComments } = await import('./language/read.mjs');
  const { openFolder } = await import('./language/places.mjs');
  const find = openFolder(options.repo);
  const { root, problems } = read(text, find);
  if (problems.length) fail(problems.map(p => `${file}:${p.line}: ${p.message}`).join('\n'));
  if (command === 'check') return console.log(`${file}: no problems`);

  const { drawPage } = await import('./page/page.mjs');
  // Comments are notes of the author. Nobody expects them in a page that gets shared.
  const page = await drawPage(root, { find, text: withoutComments(text), open: options.open }).catch(error => fail(`${file}: ${error.message}`));
  const out = resolve(options.out ?? join(dirname(file), `${basename(file, extname(file))}.html`));
  if (out === resolve(file)) fail(`${file} would be overwritten. Pick another file with -o`);
  writeFileSync(out, page);
  console.log(`${out} (${Math.ceil(page.length / 1024)} KB)`);
  if (page.length > LARGEST) console.log(`T3 Code can't show this page in a thread: it takes up to ${LARGEST / 1000} KB. Let fewer boxes open, or split the page`);
}
