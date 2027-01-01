import { execFileSync } from 'node:child_process';
import { readFileSync, realpathSync } from 'node:fs';
import { dirname, isAbsolute, join, relative, resolve, sep } from 'node:path';

const LONGEST = 60;
export const SOURCE = /^(?<path>[^:]+?)(?::(?<from>\d+)(?:-(?<to>\d+))?)?$/;

const git = (folder, ...args) => execFileSync('git', ['-C', folder, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim();

/** Copies excerpts of a repository into the page, so that a claim can be checked against the code. */
export function openRepository(folder) {
  let top, commit, checkout;
  // Only this folder is read, also when it is a part of a larger repository.
  try { checkout = git(folder, 'rev-parse', '--show-toplevel'); top = realpathSync(folder); }
  catch { throw new Error(`${folder} is not in a Git repository. Sources need one: use --repo`); }
  try { commit = git(top, 'rev-parse', '--short', 'HEAD'); } catch { commit = 'no commit'; }

  return source => {
    const { path, from, to } = SOURCE.exec(source)?.groups ?? {};
    if (!path) throw new Error(`"${source}" is not a source. Write path:10-30`);
    let file;
    try { file = realpathSync(resolve(top, path)); } catch { throw new Error(`${path} is not in ${top}`); }
    const inside = relative(top, file);
    if (isAbsolute(inside) || inside === '..' || inside.startsWith(`..${sep}`) || inside.split(sep).includes('.git')) throw new Error(`${path} is outside ${top}`);
    // Git looks at a link and at what it points to separately, so only the real path can be checked.
    if (inside !== relative(top, resolve(top, path))) throw new Error(`${path} is a link. Use ${inside}`);
    // A worktree or submodule in here has its own list of ignored files.
    if (git(dirname(file), 'rev-parse', '--show-toplevel') !== checkout) throw new Error(`${path} is in another Git checkout. Use --repo for that one`);
    // Ignored files are where secrets live, and a page gets shared.
    if (isIgnored(top, inside)) throw new Error(`${path} is ignored by Git, so it does not go into a page`);

    const lines = readFileSync(join(top, inside), 'utf8').replace(/\n$/, '').split('\n');
    const first = Number(from ?? 1), last = Number(to ?? from ?? Math.min(lines.length, LONGEST));
    if (first < 1 || last < first || last > lines.length) throw new Error(`${path} has ${lines.length} lines, so ${first}-${last} does not exist`);
    if (last - first >= LONGEST) throw new Error(`${source} is ${last - first + 1} lines long. Pick at most ${LONGEST}`);
    const edited = git(top, 'status', '--porcelain', '--', inside) !== '';
    return { path, first, code: lines.slice(first - 1, last).join('\n'), from: edited ? `${commit}, with uncommitted changes` : commit };
  };
}

function isIgnored(top, path) {
  try { git(top, 'check-ignore', '-q', '--', path); return true; }
  catch (error) { if (error.status === 1) return false; throw error; }
}
