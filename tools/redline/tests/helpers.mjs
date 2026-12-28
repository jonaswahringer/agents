import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

export const local = path => fileURLToPath(new URL(path, import.meta.url));
export const SAMPLE = local('sample-report.html');
/** The first start of a browser can take long on a machine that has just started. */
export const BROWSER_TIMEOUT = 60000;
export const isAlive = pid => { try { process.kill(pid, 0); return true; } catch { return false; } };

export async function until(find, what) {
  for (let i = 0; i < 250; i++) {
    const found = await find();
    if (found) return found;
    await new Promise(r => setTimeout(r, 20));
  }
  throw new Error(`Never happened: ${what}`);
}

/** The chat as the command people start, on a free port, with Node. */
export async function startChat(report, args = [], env = {}) {
  const child = spawn('node', [local('../redline.mjs'), 'chat', report, '--port', '0', ...args], { env: { ...process.env, ...env }, stdio: ['ignore', 'pipe', 'pipe'] });
  let said = '';
  for (const stream of [child.stdout, child.stderr]) stream.on('data', d => { said += d; });
  const url = await until(() => /http:\/\/127\.0\.0\.1:\d+/.exec(said)?.[0], `chat starts: ${said}`);
  await new Promise(r => setTimeout(r, 30));
  return {
    child, url, said: () => said,
    ask: (question, { headers, ...more } = {}) => fetch(`${url}/ask`, {
      method: 'POST', headers: { 'content-type': 'application/json', origin: url, ...headers },
      body: JSON.stringify({ question, document: [{ id: 'a', kind: 'text', text: 'One.', words: 'One.', canHide: true }, { id: 'b', kind: 'text', text: null, words: 'Two', canHide: false }] }), ...more,
    }),
    async stop(signal = 'SIGTERM') {
      if (child.exitCode === null && child.signalCode === null) child.kill(signal);
      await until(() => child.exitCode !== null || child.signalCode !== null, 'chat ends');
    },
  };
}
