import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { beforeBodyEnd, editing, without } from './add.mjs';

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8').replace(/\r\n?/g, '\n');
const SCRIPT = /<script\b[^>]*>([^]*?)<\/script>/gi;
const hash = script => `'sha256-${createHash('sha256').update(script).digest('base64')}'`;
const hashes = text => [...text.matchAll(SCRIPT)].map(m => hash(m[1]));

/** A page's own scripts could use the reader's agent, so they need permission. These are ours: editing, and the glossary of html-communication. */
const GLOSSARY = '../../../skills/jonasw/html-communication/glossary-links.md';
const known = () => new Set([...hashes(editing()), ...hashes(read(GLOSSARY))]);

/** The report with editing and the chat, and the policy it is served under. */
export function buildPage(report, { allowScripts = false } = {}) {
  let page = without(report.replace(/\r\n?/g, '\n')); // it may carry an older copy
  const chat = read('../page/chat.html').replace(/^<!--[^]*?-->\n/, '');
  const own = hashes(page), trusted = known(), extra = editing() + chat;
  page = beforeBodyEnd(page, extra) ?? page + extra;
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
