import { spawn } from 'node:child_process';
import { accessSync, constants, mkdtempSync, rmSync } from 'node:fs';
import { homedir, tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';
import { createInterface } from 'node:readline';
import { AgentError } from '../src/conversation.mjs';

const TIMEOUT_MS = 120_000, GRACE_MS = 2000;

function findClaude() {
  const folders = [...(process.env.PATH ?? '').split(delimiter), join(homedir(), '.local/bin'), '/opt/homebrew/bin', '/usr/local/bin'];
  return folders.filter(Boolean).map(folder => join(folder, 'claude')).find(path => {
    try { accessSync(path, constants.X_OK); return true; } catch { return false; }
  });
}

/** Asks once through `claude -p`, on the login of whoever runs this. */
export function createAgent({ model }) {
  return {
    async ask({ system, prompt, schema }, signal) {
      const binary = findClaude();
      if (!binary) throw new AgentError('Claude Code is not installed on this machine.');
      const folder = mkdtempSync(join(tmpdir(), 'redline-')); // nothing of the user's is where it runs
      try { return await run(binary, folder, { model, system, prompt, schema }, signal); }
      finally { rmSync(folder, { recursive: true, force: true }); }
    },
  };
}

async function run(binary, cwd, { model, system, prompt, schema }, signal) {
  signal.throwIfAborted();
  const child = spawn(binary, [
    '-p', '--output-format', 'stream-json', '--verbose', '--no-session-persistence', '--model', model,
    // No tools, no MCP servers, and none of the user's instructions, skills, hooks or settings.
    '--tools', '', '--strict-mcp-config', '--setting-sources', '', '--safe-mode', '--disable-slash-commands',
    '--system-prompt', system, '--json-schema', JSON.stringify(schema),
  ], { cwd, env: environment(), stdio: ['pipe', 'pipe', 'pipe'], detached: true }); // its own process group, so that children end with it

  let failed;
  const exited = new Promise(done => {
    child.once('error', () => { failed = new AgentError('Claude Code could not be started.'); done(); });
    child.once('exit', done);
  });
  const kill = name => { try { if (child.pid) process.kill(-child.pid, name); } catch { /* already gone */ } };
  let force;
  const stop = () => { kill('SIGTERM'); force ??= setTimeout(() => kill('SIGKILL'), GRACE_MS); };
  const limit = setTimeout(() => { failed ??= new AgentError('Claude took too long and was stopped.'); stop(); }, TIMEOUT_MS);
  signal.addEventListener('abort', stop, { once: true });

  let said = '', result, checked = false;
  child.stderr.setEncoding('utf8').on('data', d => { said = (said + d).slice(-2000); });
  child.stdin.on('error', () => {}); // it may end before it has read everything
  child.stdin.end(prompt);
  const lines = createInterface({ input: child.stdout });
  // Something the process started can keep its output open, so its end counts as well.
  void exited.then(() => setTimeout(() => lines.close(), 200));

  try {
    for await (const line of lines) {
      let message;
      try { message = JSON.parse(line); } catch { continue; }
      if (message.type === 'system' && message.subtype === 'init') {
        checked = hasNoTools(message);
        if (!checked) { failed = new AgentError('This version of Claude Code gives the agent tools, so it was stopped.'); break; }
      }
      if (message.type === 'result') { result = message; break; }
    }
    signal.throwIfAborted();
    if (failed) throw failed;
    if (!result || result.is_error || result.subtype !== 'success') throw failure(`${result?.result ?? ''} ${said}`);
    if (!checked) throw new AgentError('This version of Claude Code didn’t say which tools the agent has, so its answer was left out.');
    return result.structured_output;
  } finally {
    clearTimeout(limit);
    signal.removeEventListener('abort', stop);
    stop();
    await exited;
    clearTimeout(force);
    kill('SIGKILL'); // whatever the process left behind
  }
}

/** Claude Code names its tools before it starts. StructuredOutput is only the form the answer has to fill in. */
const hasNoTools = init => Array.isArray(init.tools) && init.tools.every(t => t === 'StructuredOutput') && !init.mcp_servers?.length;

/** With an API key in the environment `claude` would bill the API instead of the subscription. */
const environment = () => Object.fromEntries(Object.entries(process.env).filter(([name]) => !/^(ANTHROPIC_|CLAUDECODE$|CLAUDE_CODE_)/.test(name)));

function failure(said) {
  if (/\/login|not logged in|log in|authenticat|oauth/i.test(said)) return new AgentError('Claude Code is not signed in on this machine. Run `claude` once and sign in.');
  if (/(usage|session|weekly|rate|5-hour) limit|hit your limit|429/i.test(said)) return new AgentError('The Claude allowance is used up for now.');
  return new AgentError('Claude stopped before it could answer.');
}
