#!/usr/bin/env node
import { parseArgs } from 'node:util';
import { HOST, startServer } from './src/server.mjs';

const USAGE = `usage: docchat.mjs <report.html> [--port 4870] [--agent claude|fake] [--model haiku] [--allow-scripts]

Opens a report on this machine with an agent to ask about it.
  --allow-scripts  also run scripts of the report that don't come from the html-communication skill`;

let options, report;
try {
  const parsed = parseArgs({
    allowPositionals: true,
    options: {
      port: { type: 'string', default: '4870' }, agent: { type: 'string', default: 'claude' }, model: { type: 'string', default: 'haiku' },
      'allow-scripts': { type: 'boolean', default: false }, help: { type: 'boolean', short: 'h', default: false },
    },
  });
  options = parsed.values;
  [report] = parsed.positionals;
  if (parsed.positionals.length !== 1 || !/^\d+$/.test(options.port) || !['claude', 'fake'].includes(options.agent)) throw new Error();
} catch (error) {
  if (error.message) console.error(error.message);
  console.error(USAGE);
  process.exit(options?.help ? 0 : 2);
}

const { createAgent } = await import(`./agents/${options.agent}.mjs`);
const agent = createAgent({ model: options.model });
let server;
try {
  server = await startServer({ report, agent, port: Number(options.port), allowScripts: options['allow-scripts'] });
} catch (error) {
  console.error(error.code === 'EADDRINUSE' ? `Port ${options.port} is taken. Pick another with --port.` : error.message);
  process.exit(1);
}
console.log(`http://${HOST}:${server.port}/`);
if (server.blockedScripts) console.log(`${server.blockedScripts} script(s) of the report don't run here. Add --allow-scripts if you trust them.`);

// An agent runs in a process group of its own, so it would outlive a server that just ends:
// also when the terminal closes, or when the signal comes again while the server is closing.
let closing;
for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.on(signal, () => { closing ??= server.close().then(() => process.exit(0)); });
