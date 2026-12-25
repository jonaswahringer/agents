import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

export const local = path => fileURLToPath(new URL(path, import.meta.url));
export const SAMPLE = local('../../../skills/jonasw/html-communication/scripts/fixtures/sample-report.html');
export const isAlive = pid => { try { process.kill(pid, 0); return true; } catch { return false; } };

export async function until(find, what) {
  for (let i = 0; i < 250; i++) {
    const found = await find();
    if (found) return found;
    await new Promise(r => setTimeout(r, 20));
  }
  throw new Error(`Never happened: ${what}`);
}

/** Docchat as the command people start, on a free port, with Node. */
export async function startDocchat(report, args = [], env = {}) {
  const child = spawn('node', [local('../docchat.mjs'), report, '--port', '0', ...args], { env: { ...process.env, ...env }, stdio: ['ignore', 'pipe', 'pipe'] });
  let said = '';
  for (const stream of [child.stdout, child.stderr]) stream.on('data', d => { said += d; });
  const url = await until(() => /http:\/\/127\.0\.0\.1:\d+/.exec(said)?.[0], `docchat starts: ${said}`);
  await new Promise(r => setTimeout(r, 30));
  return {
    child, url, said: () => said,
    ask: (question, { headers, ...more } = {}) => fetch(`${url}/ask`, {
      method: 'POST', headers: { 'content-type': 'application/json', origin: url, ...headers },
      body: JSON.stringify({ question, document: [{ id: 'a', kind: 'text', text: 'One.', words: 'One.', canHide: true }, { id: 'b', kind: 'text', text: null, words: 'Two', canHide: false }] }), ...more,
    }),
    async stop(signal = 'SIGTERM') {
      if (child.exitCode === null && child.signalCode === null) child.kill(signal);
      await until(() => child.exitCode !== null || child.signalCode !== null, 'docchat ends');
    },
  };
}
