import { execFileSync } from 'node:child_process';
import { readFileSync, realpathSync, statSync } from 'node:fs';
import { dirname, resolve, sep } from 'node:path';

const PLACE = /^(?<path>[^:]+?)(?::(?<from>\d+)(?:-(?<to>\d+))?)?$/;
const GITHUB = /^(?:(?:https?|ssh|git):\/\/(?:[^@/]*@)?github\.com(?::\d+)?\/|(?:[^@/]*@)?github\.com:)(?<name>[\w.-]+\/[\w.-]+?)(?:\.git)?\/?$/;

/**
 * Looks up places in code, such as "src/api.ts:10-32", so that a diagram never points at something that isn't there.
 * The page gets a link to them, and never the code itself.
 */
export function openFolder(folder) {
  // Starting Git takes longer than drawing, and many places are in the same file.
  const addressOf = once(onGitHub);
  return once(place => look(folder, place, addressOf));
}

/** Remembers the answers. */
function once(ask) {
  const known = new Map();
  return question => {
    if (!known.has(question)) known.set(question, ask(question));
    return known.get(question);
  };
}

function look(folder, place, addressOf) {
  const { path, from, to = from } = PLACE.exec(place)?.groups ?? {};
  if (!path) throw new Error(`"${place}" is not a place in code. Write path:10-30`);
  const missing = new Error(`${path} is not a file in ${resolve(folder)}. Pick the folder with --repo`);
  let top, file;
  // The native version also settles upper and lower case, which a Mac treats as the same.
  try { [top, file] = [folder, resolve(folder, path)].map(p => realpathSync.native(p)); } catch { throw missing; }
  // A link into another repository would put the name of that one on the page.
  if (!file.startsWith(top.endsWith(sep) ? top : top + sep)) throw new Error(`${path} is outside ${top}. Pick the folder with --repo`);
  // Reading a pipe would wait forever.
  if (!statSync(file).isFile()) throw missing;
  const lines = readFileSync(file, 'utf8').split(/(?<=\n)/).filter(Boolean).length;
  if (from && (from < 1 || Number(to) < Number(from) || Number(to) > lines)) throw new Error(`${path} has ${lines} lines, so ${from}-${to} does not exist`);
  const url = addressOf(file);
  // Without plain=1, GitHub shows a Markdown file as a text without lines.
  return { place, url: url && from ? `${url}?plain=1#L${from}-L${to}` : url };
}

/** The address of a file as it is now, or null if GitHub doesn't have it like that, as far as the last fetch or push tells. */
function onGitHub(file) {
  const git = (...args) => execFileSync('git', ['-C', dirname(file), '--literal-pathspecs', ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).replace(/[\0\n]$/, '');
  try {
    const path = git('ls-files', '-z', '--full-name', '--error-unmatch', '--', file);
    const { name } = GITHUB.exec(git('remote', 'get-url', 'origin')).groups;
    // The commit that last changed the file is on GitHub more often than the newest one.
    const commit = git('log', '-1', '--format=%H', '--', file);
    // Compares the bytes themselves, because Git can be told not to notice changes, or to change files on the way in.
    if (git('hash-object', '--no-filters', '--', file) !== git('rev-parse', `${commit}:${path}`)) return null;
    if (!git('for-each-ref', '--count=1', '--contains', commit, 'refs/remotes/origin')) return null;
    return `https://github.com/${name}/blob/${commit}/${path.split('/').map(encodeURIComponent).join('/')}`;
  } catch { return null; }
}
