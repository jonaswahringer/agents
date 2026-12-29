#!/usr/bin/env node
// Stands in for `claude -p`. The question says how to behave; calls.log next to it says what happened.
import { spawn } from 'node:child_process';
import { appendFileSync } from 'node:fs';
import { dirname, join } from 'node:path';

let prompt = '';
for await (const chunk of process.stdin) prompt += chunk;
const { question } = JSON.parse(prompt);
const note = (pid, what) => appendFileSync(join(dirname(process.argv[1]), 'calls.log'), `${JSON.stringify({ what, pid, question, args: process.argv.slice(2), key: process.env.ANTHROPIC_API_KEY ?? null, cwd: process.cwd() })}\n`);
const out = value => process.stdout.write(`${JSON.stringify(value)}\n`);
const result = more => out({ type: 'result', subtype: 'success', is_error: false, ...more });

if (question === 'stubborn') process.on('SIGTERM', () => {});
if (question === 'family') {
  // A child that keeps the output open and ignores being asked to end.
  const child = spawn('sh', ['-c', 'trap "" TERM; echo; sleep 30; sleep 30'], { stdio: ['ignore', 'pipe', 'inherit'] });
  await new Promise(r => child.stdout.once('data', r));
  note(child.pid, 'child');
}
note(process.pid, 'claude');
if (question !== 'no list') out({ type: 'system', subtype: 'init', tools: question === 'tools' ? ['Bash', 'StructuredOutput'] : ['StructuredOutput'], mcp_servers: question === 'mcp' ? [{ name: 'mail' }] : [] });
if (['hang', 'stubborn', 'tools', 'mcp'].includes(question)) setInterval(() => {}, 1000);
else if (question === 'signed out') { result({ is_error: true, result: 'Not logged in · Please run /login' }); process.exitCode = 1; }
else if (question === 'crash') { process.stderr.write('secret detail'); process.exitCode = 3; }
else result({ structured_output: { answer: `Answer to ${question}`, edits: [] } });
