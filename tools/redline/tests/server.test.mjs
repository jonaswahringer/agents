import { afterAll, beforeAll, describe, expect, test } from 'bun:test';
import { existsSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { request } from 'node:http';
import { connect } from 'node:net';
import { networkInterfaces, tmpdir } from 'node:os';
import { join } from 'node:path';
import { isAlive, local, SAMPLE, startChat, until } from './helpers.mjs';

/** Sends exactly these headers, which fetch would not. */
const raw = (url, { method = 'POST', path = '/ask', headers = {}, body = '{}' }) => new Promise((resolve, reject) => {
  const { port } = new URL(url);
  const r = request({ host: '127.0.0.1', port, method, path, headers: { 'content-type': 'application/json', ...headers } }, response => {
    let text = '';
    response.on('data', d => { text += d; }).on('end', () => resolve({ status: response.statusCode, headers: response.headers, text }));
  });
  r.on('error', reject).end(method === 'POST' ? body : undefined);
});

describe('who may ask', () => {
  let chat;
  beforeAll(async () => { chat = await startChat(SAMPLE, ['--agent', 'fake']); });
  afterAll(() => chat.stop());

  test('the page from here gets an answer', async () => {
    const response = await chat.ask('hello');
    expect(response.status).toBe(200);
    expect((await response.json()).answer).toContain('2 blocks');
  });

  test('pages from elsewhere are refused, whatever they claim', async () => {
    const host = chat.url.slice(7), port = new URL(chat.url).port;
    for (const origin of [undefined, 'null', 'https://example.com', 'file://', 'http://127.0.0.1', `http://127.0.0.1:${+port + 1}`, `https://${host}`, `http://localhost:${port}`, `http://127.0.0.1.example.com:${port}`, `${chat.url}/`, `${chat.url} https://example.com`]) {
      expect((await raw(chat.url, { headers: { host, ...(origin === undefined ? {} : { origin }) } })).status, `origin ${origin}`).toBe(403);
    }
    for (const name of ['example.com', `example.com:${port}`, `127.0.0.1.example.com:${port}`, `localhost.example.com:${port}`, '127.0.0.1', `127.0.0.1:${port}.`, `0.0.0.0:${port}`, `[::1]:${port}`]) {
      for (const [method, path] of [['POST', '/ask'], ['GET', '/']]) {
        expect((await raw(chat.url, { method, path, headers: { host: name, origin: `http://${name}` } })).status, `${method} for host ${name}`).toBe(403);
      }
    }
  });

  test('no other site is allowed to read or prepare anything', async () => {
    const host = chat.url.slice(7);
    const preflight = await raw(chat.url, { method: 'OPTIONS', headers: { host, origin: 'https://example.com', 'access-control-request-method': 'POST', 'access-control-request-headers': 'content-type' } });
    expect(preflight.status).toBe(404);
    expect(Object.keys(preflight.headers).filter(h => h.startsWith('access-control'))).toEqual([]);
    for (const type of ['text/plain', 'application/x-www-form-urlencoded', 'multipart/form-data', '']) {
      expect((await raw(chat.url, { headers: { host, origin: chat.url, 'content-type': type } })).status, `type ${type}`).toBe(415);
    }
  });

  test('it listens on loopback only', async () => {
    const outside = Object.values(networkInterfaces()).flat().filter(i => i.family === 'IPv4' && !i.internal).map(i => i.address);
    for (const address of outside) {
      const open = await new Promise(resolve => {
        const socket = connect({ host: address, port: Number(new URL(chat.url).port), timeout: 1000 });
        socket.on('connect', () => { socket.destroy(); resolve(true); }).on('error', () => resolve(false)).on('timeout', () => { socket.destroy(); resolve(false); });
      });
      expect(open).toBe(false);
    }
  });

  test('requests that are no question are refused', async () => {
    const send = body => raw(chat.url, { headers: { host: chat.url.slice(7), origin: chat.url }, body });
    for (const body of ['', '{', '[]', 'null', '{"question":""}', '{"question":"x"}', '{"question":"x","document":[{"id":1}]}', JSON.stringify({ question: 'x'.repeat(5000), document: [] })]) {
      expect((await send(body)).status, body.slice(0, 50)).toBe(400);
    }
    expect((await send(JSON.stringify({ question: 'x', document: [], more: 'x'.repeat(2 ** 21) }))).status).toBe(413);
    expect((await fetch(`${chat.url}/../redline.mjs`)).status).toBe(404);
    expect((await fetch(`${chat.url}/%2e%2e%2fredline.mjs`)).status).toBe(404);
  });

  test('one question at a time, and leaving frees the place', async () => {
    const leave = new AbortController();
    const first = chat.ask('wait', { signal: leave.signal }).catch(() => 'left');
    await until(async () => (await chat.ask('hello')).status === 429, 'the place is taken');
    leave.abort();
    expect(await first).toBe('left');
    await until(async () => (await chat.ask('hello')).status === 200, 'the place is free');
  });

  test('only edits that fit the document reach the page', async () => {
    const edits = [
      { block: 'a', action: 'change', text: 'Uno.' }, { block: 'a', action: 'hide' }, { block: 'nowhere', action: 'hide' }, { block: 'b', action: 'change', text: 'no text to change' },
      { block: 'b', action: 'hide' }, { block: '__proto__', action: 'hide' }, { block: 'a', action: 'run', text: 'rm' }, null, 'x',
    ];
    const reply = await (await chat.ask(JSON.stringify({ answer: 'ok', edits, run: 'ls' }))).json();
    expect(reply).toEqual({ answer: 'ok', edits: [{ block: 'a', action: 'change', text: 'Uno.' }], left: 8 });
    expect((await chat.ask('{"answer":5}')).status).toBe(502);
  });

  test('scripts of the report that the skill did not give it do not run, unless allowed', async () => {
    const folder = mkdtempSync(join(tmpdir(), 'redline-page-'));
    const file = join(folder, 'my "own" report.html');
    writeFileSync(file, '<!doctype html><title>x</title><main><p>x</p></main><script>window.mine = 1</script><script src="https://example.com/a.js"></script>');
    const strict = await startChat(file, ['--agent', 'fake']), open = await startChat(file, ['--agent', 'fake', '--allow-scripts']);
    try {
      expect(strict.said()).toContain("2 script(s) of the page don't run here");
      const policy = async d => (await fetch(`${d.url}/`)).headers.get('content-security-policy');
      expect(await policy(strict)).toMatch(/script-src ('sha256-[^']+' ?)+;/);
      expect(await policy(strict)).toContain("frame-ancestors 'none'");
      expect(await policy(open)).toContain("script-src 'unsafe-inline';");
    } finally { await Promise.all([strict.stop(), open.stop()]); rmSync(folder, { recursive: true }); }
  });
});

test('a page in an older encoding is served as it reads', async () => {
  const folder = mkdtempSync(join(tmpdir(), 'redline-encoding-')), file = join(folder, 'old.html');
  for (const [name, bytes] of [
    ['declared', Buffer.from('<meta charset="windows-1252"><body><p>caf\xe9 \x93x\x94</p></body>', 'latin1')],
    ['not declared', Buffer.from('<body><p>caf\xe9 \x93x\x94</p></body>', 'latin1')],
    ['UTF-16', Buffer.from('\ufeff<body><p>café “x”</p></body>', 'utf16le')],
    ['declared elsewhere', Buffer.from('<!-- <meta charset="windows-1252"> --><meta name="description" content="on charset=latin1"><script>"<meta charset=latin1>"</script><meta content="text/html; charset=utf-8" http-equiv=Content-Type><body><p>café “x”</p></body>')],
    ['UTF-8', Buffer.from('<body><p>café “x”</p></body>')],
  ]) {
    writeFileSync(file, bytes);
    const chat = await startChat(file, ['--agent', 'fake']);
    try { expect(await (await fetch(`${chat.url}/`)).text(), name).toContain('<p>café “x”</p>'); } finally { await chat.stop(); }
  }
  rmSync(folder, { recursive: true });
});

describe('claude, with a stand-in for the command', () => {
  let folder;
  const calls = () => (existsSync(join(folder, 'calls.log')) ? readFileSync(join(folder, 'calls.log'), 'utf8').trim().split('\n').map(l => JSON.parse(l)) : []);
  const start = () => startChat(SAMPLE, [], { PATH: `${folder}:${process.env.PATH}`, ANTHROPIC_API_KEY: 'must not be used', CLAUDE_CODE_USE_BEDROCK: '1' });
  beforeAll(() => { folder = mkdtempSync(join(tmpdir(), 'redline-claude-')); symlinkSync(local('fake-claude.mjs'), join(folder, 'claude')); });
  afterAll(() => { for (const { pid } of calls()) if (isAlive(pid)) process.kill(pid, 'SIGKILL'); rmSync(folder, { recursive: true, force: true }); });
  const pidOf = async (question, what = 'claude') => (await until(() => calls().findLast(c => c.question === question && c.what === what), `${question} runs`)).pid;

  test('it is asked without tools, settings or an API key, in an empty folder', async () => {
    const chat = await start();
    try {
      expect(await (await chat.ask('hello')).json()).toEqual({ answer: 'Answer to hello', edits: [], left: 0 });
      const { args, key, cwd } = calls().at(-1);
      const after = name => args[args.indexOf(name) + 1];
      expect([after('--tools'), after('--setting-sources'), after('--model'), key]).toEqual(['', '', 'haiku', null]);
      for (const flag of ['--strict-mcp-config', '--safe-mode', '--no-session-persistence', '--disable-slash-commands']) expect(args).toContain(flag);
      expect(args.join(' ')).not.toContain('hello'); // other users of the machine can read arguments
      expect(cwd).toContain('redline-');
      expect(existsSync(cwd)).toBe(false);
    } finally { await chat.stop(); }
  });

  test('a claude that has tools or MCP servers, or doesn’t say, gives no answer', async () => {
    const chat = await start();
    try {
      for (const [question, says] of [['tools', 'gives the agent tools'], ['mcp', 'gives the agent tools'], ['no list', 'didn’t say which tools']]) {
        const response = await chat.ask(question);
        expect(response.status).toBe(502);
        expect((await response.json()).error).toContain(says);
        expect(isAlive(await pidOf(question))).toBe(false);
      }
    } finally { await chat.stop(); }
  });

  test('problems are explained without details from the machine', async () => {
    const chat = await start();
    try {
      expect((await (await chat.ask('signed out')).json()).error).toContain('not signed in');
      expect((await (await chat.ask('crash')).json()).error).toBe('Claude stopped before it could answer.');
    } finally { await chat.stop(); }
  });

  test('an answer arrives although something claude started keeps running, which is ended', async () => {
    const chat = await start();
    try {
      const began = Date.now();
      expect((await chat.ask('family')).status).toBe(200);
      expect(Date.now() - began).toBeLessThan(3000);
      const child = await pidOf('family', 'child');
      await until(() => !isAlive(child), 'the child ends');
    } finally { await chat.stop(); }
  });

  test('a reader who leaves stops claude, also one that ignores the first signal', async () => {
    const chat = await start();
    try {
      const leave = new AbortController();
      void chat.ask('stubborn', { signal: leave.signal }).catch(() => {});
      const pid = await pidOf('stubborn');
      leave.abort();
      await until(() => !isAlive(pid), 'claude ends');
    } finally { await chat.stop(); }
  });

  for (const signals of [['SIGINT'], ['SIGTERM'], ['SIGHUP'], ['SIGINT', 'SIGINT']]) {
    test(`${signals.join(' twice, ')} ends chat and its claude`, async () => {
      const chat = await start(), question = signals.length > 1 ? 'stubborn' : 'hang', before = calls().length;
      void chat.ask(question).catch(() => {});
      const { pid } = await until(() => calls().slice(before).find(c => c.what === 'claude'), 'claude runs');
      for (const signal of signals) { chat.child.kill(signal); await new Promise(r => setTimeout(r, 100)); }
      await chat.stop();
      expect(isAlive(pid)).toBe(false);
    });
  }

  test('chat closes while someone is still sending', async () => {
    const chat = await start();
    const socket = connect({ host: '127.0.0.1', port: Number(new URL(chat.url).port) });
    socket.on('error', () => {});
    socket.write(`POST /ask HTTP/1.1\r\nhost: ${chat.url.slice(7)}\r\norigin: ${chat.url}\r\ncontent-type: application/json\r\ncontent-length: 1000\r\n\r\n{"question":`);
    await new Promise(r => setTimeout(r, 100));
    await chat.stop();
    socket.destroy();
  });
});
