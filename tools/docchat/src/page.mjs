import { createHash } from 'node:crypto';
import { readdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const skill = new URL('../../../skills/jonasw/html-communication/', import.meta.url);
const read = url => readFileSync(url, 'utf8').replace(/\r\n?/g, '\n');
const SCRIPT = /<script\b[^>]*>([^]*?)<\/script>/gi;
const hash = script => `'sha256-${createHash('sha256').update(script).digest('base64')}'`;
const hashes = text => [...text.matchAll(SCRIPT)].map(m => hash(m[1]));

/** Scripts the skill gives to reports. A report's own scripts could use the reader's agent, so they need permission. */
const known = () => new Set(readdirSync(fileURLToPath(skill)).filter(f => /\.(html|md)$/.test(f)).flatMap(f => hashes(read(new URL(f, skill)))));

/** The report with its blocks and the chat, and the policy it is served under. */
export function buildPage(report, { allowScripts = false } = {}) {
  let page = report.replace(/\r\n?/g, '\n');
  const chat = read(new URL('../chat.html', import.meta.url)).replace(/^<!--[^]*?-->\n/, '');
  const add = page.includes('<!-- report-blocks: ') ? chat : read(new URL('report-blocks.html', skill)) + chat;
  const own = hashes(page), trusted = known();
  const end = page.toLowerCase().lastIndexOf('</body>');
  page = end < 0 ? page + add : page.slice(0, end) + add + page.slice(end);
  const scripts = allowScripts ? `'unsafe-inline'` : [...trusted, ...hashes(chat)].join(' ');
  return {
    html: page,
    blockedScripts: allowScripts ? 0 : own.filter(h => !trusted.has(h)).length,
    policy: [
      `default-src 'none'`, `script-src ${scripts}`, `style-src 'unsafe-inline'`, `img-src https: data:`, `media-src data:`, `font-src data:`,
      `connect-src 'self'`, `base-uri 'none'`, `form-action 'none'`, `frame-ancestors 'none'`,
    ].join('; '),
  };
}
