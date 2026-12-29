import { readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { basename, resolve } from 'node:path';
import { AgentError, converse, readRequest } from './conversation.mjs';
import { decode } from './decode.mjs';
import { buildPage } from './page.mjs';

/** There is no login, and whoever can ask uses this account's agent. So it never listens on the network. */
export const HOST = '127.0.0.1';
const MAX_BODY = 1024 * 1024;

export async function startServer({ report, agent, port, allowScripts }) {
  const file = resolve(report);
  const build = () => buildPage(decode(readFileSync(file)), { allowScripts });
  const { blockedScripts } = build(); // fails now rather than in the browser
  const path = `/${encodeURIComponent(basename(file))}`;
  let running, hosts;

  const server = createServer((request, response) => {
    // A web page can reach loopback through a name it controls. The Host header gives that away.
    if (!hosts.includes(request.headers.host)) return reply(response, 403, { error: 'unknown host' });
    if (request.method === 'GET' && request.url === '/') return void response.writeHead(302, { location: path }).end();
    if (request.method === 'GET' && request.url === path) return page(response);
    if (request.method === 'POST' && request.url === '/ask') return ask(request, response);
    reply(response, 404, { error: 'not found' });
  });

  function page(response) {
    let built;
    try { built = build(); } catch { return reply(response, 404, { error: 'the report is gone' }); }
    response.writeHead(200, {
      'content-type': 'text/html; charset=utf-8', 'content-security-policy': built.policy, 'cache-control': 'no-store',
      'x-content-type-options': 'nosniff', 'referrer-policy': 'no-referrer', 'cross-origin-resource-policy': 'same-origin', 'cross-origin-opener-policy': 'same-origin',
    }).end(built.html);
  }

  function ask(request, response) {
    // Browsers name the page that asks. Only the page from here may: not other sites, other
    // ports, or files, whose origin is "null" just like that of any sandboxed frame.
    if (request.headers.origin !== `http://${request.headers.host}`) return reply(response, 403, { error: 'unknown origin' });
    if (!/^application\/json\b/i.test(request.headers['content-type'] ?? '')) return reply(response, 415, { error: 'send application/json' });
    if (running) return reply(response, 429, { error: 'Another question is still being answered.' });
    const controller = new AbortController(), entry = { controller };
    response.once('close', () => { if (!response.writableFinished) controller.abort(); });
    running = entry;
    entry.finished = answer(request, response, controller.signal).finally(() => { if (running === entry) running = undefined; });
  }

  async function answer(request, response, signal) {
    const gone = new Promise(done => signal.addEventListener('abort', done, { once: true }));
    const body = await Promise.race([readBody(request), gone]);
    if (signal.aborted) { request.destroy(); return; } // nobody waits for a sender who is slow or gone
    if (body === TOO_LONG) return reply(response, 413, { error: 'This report is too long to ask about.' });
    const asked = readRequest(body);
    if (!asked) return reply(response, 400, { error: 'This is not a question about a report.' });
    try {
      reply(response, 200, await converse(agent, asked, signal));
    } catch (error) {
      if (!signal.aborted) reply(response, 502, { error: error instanceof AgentError ? error.message : 'The agent could not answer.' });
    }
  }

  await new Promise((done, failed) => { server.once('error', failed).listen({ host: HOST, port, exclusive: true }, done); });
  const own = server.address().port;
  hosts = [`${HOST}:${own}`, `localhost:${own}`];
  return {
    port: own,
    blockedScripts,
    /** Stops listening, and returns once a running agent is gone too. */
    async close() {
      const closed = new Promise(done => { server.close(done); });
      running?.controller.abort();
      await running?.finished;
      server.closeAllConnections();
      await closed;
    },
  };
}

function reply(response, status, body) {
  if (response.destroyed) return;
  response.writeHead(status, { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store', 'x-content-type-options': 'nosniff' });
  response.end(JSON.stringify(body));
}

const TOO_LONG = Symbol('too long');
async function readBody(request) {
  const chunks = [];
  let size = 0;
  try {
    for await (const chunk of request) {
      size += chunk.length;
      if (size <= MAX_BODY) chunks.push(chunk); // the rest is read and dropped, so that the answer arrives
      else if (size > 20 * MAX_BODY) { request.destroy(); break; }
    }
    return size > MAX_BODY ? TOO_LONG : JSON.parse(Buffer.concat(chunks).toString('utf8'));
  } catch { return undefined; }
}
