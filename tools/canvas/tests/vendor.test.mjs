/* Nobody can read the bundle in a review, so CI builds it again and compares. Needs the network: CI=1 runs it anywhere. */
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { cpSync, mkdtempSync, readdirSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'bun:test';
import { local } from './helpers.mjs';

test.skipIf(!process.env.CI)('the bundle, fonts and licenses are what build.sh makes', () => {
  const folder = mkdtempSync(join(tmpdir(), 'canvas-vendor-'));
  try {
    cpSync(local('../vendor'), folder, { recursive: true });
    execFileSync(join(folder, 'build.sh'), { stdio: 'pipe' });
    const same = name => readFileSync(join(folder, name)).equals(readFileSync(join(local('../vendor'), name)));
    assert.deepEqual(readdirSync(folder).filter(name => !same(name)), [], 'run vendor/build.sh and commit what it changes');
  } finally { rmSync(folder, { recursive: true }); }
}, 120000);
