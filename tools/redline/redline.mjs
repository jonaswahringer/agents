import { parseArgs } from 'node:util';

const USAGE = `usage: redline add <page.html>...
       redline chat <page.html> [--port 4870] [--agent claude|fake] [--model haiku] [--allow-scripts]

add   makes finished HTML pages editable for whoever reads them, or updates pages that already are
chat  opens a page on this machine with an agent to ask about it and to suggest edits
      --allow-scripts  also run the page's own scripts, which could then use the agent too`;

function fail(message, code = 1) { console.error(message); process.exit(code); }

const [command, ...rest] = process.argv.slice(2);
if (command === 'add') await add(rest);
else if (command === 'chat') await chat(rest);
else if (['help', '--help', '-h'].includes(command)) console.log(USAGE);
else fail(USAGE, 2);

async function add(files) {
  if (!files.length || files.some(f => f.startsWith('-'))) fail(USAGE, files.includes('--help') ? 0 : 2);
  const { addTo } = await import('./src/add.mjs');
  for (const file of files) {
    try { addTo(file); console.log(`Editable now: ${file}`); }
    catch (error) { console.error(`${file}: ${error.code === 'ENOENT' ? 'no such file' : error.message}`); process.exitCode = 1; }
  }
}

async function chat(args) {
  let options, files;
  try {
    ({ values: options, positionals: files } = parseArgs({
      args, allowPositionals: true,
      options: {
        port: { type: 'string', default: '4870' }, agent: { type: 'string', default: 'claude' }, model: { type: 'string', default: 'haiku' },
        'allow-scripts': { type: 'boolean', default: false },
      },
    }));
  } catch (error) { fail(`${error.message}\n${USAGE}`, 2); }
  if (files.length !== 1 || !/^\d+$/.test(options.port) || !['claude', 'fake'].includes(options.agent)) fail(USAGE, 2);

  const [{ HOST, startServer }, { createAgent }] = await Promise.all([import('./src/server.mjs'), import(`./agents/${options.agent}.mjs`)]);
  let server;
  try {
    server = await startServer({ report: files[0], agent: createAgent({ model: options.model }), port: Number(options.port), allowScripts: options['allow-scripts'] });
  } catch (error) {
    fail(error.code === 'EADDRINUSE' ? `Port ${options.port} is taken. Pick another with --port.` : error.message);
  }
  console.log(`http://${HOST}:${server.port}/`);
  if (server.blockedScripts) console.log(`${server.blockedScripts} script(s) of the page don't run here. Add --allow-scripts if you trust them.`);

  // An agent runs in a process group of its own, so it would outlive a server that just ends:
  // also when the terminal closes, or when the signal comes again while the server is closing.
  let closing;
  for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.on(signal, () => { closing ??= server.close().then(() => process.exit(0)); });
}
