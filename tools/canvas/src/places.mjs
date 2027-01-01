import { execFileSync } from 'node:child_process';
import { readFileSync, realpathSync } from 'node:fs';
import { dirname, resolve } from 'node:path';

const PLACE = /^(?<path>[^:]+?)(?::(?<from>\d+)(?:-(?<to>\d+))?)?$/;
const GITHUB = /github\.com[:/](?<name>[\w.-]+\/[\w.-]+?)(?:\.git)?\/?$/;

/**
 * Looks up places in code, such as "src/api.ts:10-32", so that a picture never points at something that isn't there.
 * The page gets a link to them, and never the code itself.
 */
export function openFolder(folder) {
  const found = new Map();
  return place => {
    if (!found.has(place)) found.set(place, look(folder, place));
    return found.get(place);
  };
}

function look(folder, place) {
  const { path, from, to = from } = PLACE.exec(place)?.groups ?? {};
  if (!path) throw new Error(`"${place}" is not a place in code. Write path:10-30`);
  let file, lines;
  try {
    file = realpathSync(resolve(folder, path));
    lines = readFileSync(file, 'utf8').replace(/\n$/, '').split('\n').length;
  } catch { throw new Error(`${path} is not a file in ${resolve(folder)}. Pick the folder with --repo`); }
  if (from && (from < 1 || Number(to) < Number(from) || Number(to) > lines)) throw new Error(`${path} has ${lines} lines, so ${from}-${to} does not exist`);
  const url = onGitHub(file);
  // Without plain=1, GitHub shows a Markdown file as a text without lines.
  return { place, url: url && from ? `${url}?plain=1#L${from}-L${to}` : url };
}

/** The address of a file as it is now, or null if GitHub doesn't have it like that. */
function onGitHub(file) {
  const git = (...args) => execFileSync('git', ['-C', dirname(file), ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim();
  try {
    const path = git('ls-files', '--full-name', '--error-unmatch', '--', file);
    if (git('status', '--porcelain', '--', file)) return null;
    const { name } = GITHUB.exec(git('remote', 'get-url', 'origin')).groups;
    // The commit that last changed the file is on GitHub more often than the newest one.
    const commit = git('log', '-1', '--format=%H', '--', file);
    if (!git('for-each-ref', '--count=1', '--contains', commit, 'refs/remotes/origin')) return null;
    return `https://github.com/${name}/blob/${commit}/${path.split('/').map(encodeURIComponent).join('/')}`;
  } catch { return null; }
}
