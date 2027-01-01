import { readFileSync, writeFileSync } from 'node:fs';
import { basename, dirname, extname, join, resolve } from 'node:path';
import { parseArgs } from 'node:util';

const USAGE = `usage: canvas guide
       canvas check <file.canvas>
       canvas draw <file.canvas> [-o page.html] [--repo folder]

guide  prints how to write canvas text, with every component
check  lists the problems of a file
draw   turns a file into one HTML page that works offline
       --repo  the folder that "path:10-30" sources are in. Without it: the current folder`;

function fail(message, code = 1) { console.error(message); process.exit(code); }

let options, positionals;
try {
  ({ values: options, positionals } = parseArgs({ allowPositionals: true, options: { out: { type: 'string', short: 'o' }, repo: { type: 'string', default: '.' }, help: { type: 'boolean', short: 'h' } } }));
} catch (error) { fail(`${error.message}\n${USAGE}`, 2); }

const [command, file, ...others] = positionals;
if (options.help || command === 'help') console.log(USAGE);
else if (command === 'guide' && !file) {
  const { guide } = await import('./src/guide.mjs');
  process.stdout.write(guide());
} else if (['check', 'draw'].includes(command) && file && !others.length) await make(command, file);
else fail(USAGE, 2);

async function make(command, file) {
  let text;
  try { text = readFileSync(file, 'utf8'); } catch (error) { fail(`${file}: ${error.code === 'ENOENT' ? 'no such file' : error.message}`); }
  const { read } = await import('./src/read.mjs');
  const { root, problems } = read(text);
  if (problems.length) fail(problems.map(p => `${file}:${p.line}: ${p.message}`).join('\n'));

  const { drawPage } = await import('./src/draw.mjs');
  let page;
  // `check` draws too, because that is when sources are looked up.
  try { page = await drawPage(root, { repo: options.repo }); } catch (error) { fail(`${file}: ${error.message}`); }
  if (command === 'check') return console.log(`${file}: no problems`);
  const out = resolve(options.out ?? join(dirname(file), `${basename(file, extname(file))}.html`));
  if (out === resolve(file)) fail(`${file} would be overwritten. Pick another file with -o`);
  writeFileSync(out, page);
  console.log(`${out} (${Math.ceil(page.length / 1024)} KB)`);
}
