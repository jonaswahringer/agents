import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

export const local = path => fileURLToPath(new URL(path, import.meta.url));
export const ROOT = local('../../..');

/** The command as people start it, with Node. */
export const canvas = (...args) => {
  const { status, stdout, stderr } = spawnSync(local('../canvas'), args, { encoding: 'utf8', cwd: ROOT, timeout: 20000 });
  return { status, out: stdout, err: stderr };
};

export function workspace() {
  const folder = mkdtempSync(join(tmpdir(), 'canvas test '));
  return {
    folder,
    file: (name, text) => { const path = join(folder, name); writeFileSync(path, text); return path; },
    remove: () => rmSync(folder, { recursive: true, force: true }),
  };
}
