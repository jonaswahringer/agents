#!/usr/bin/env bash
# Rebuilds deps.mjs, the fonts and LICENSES from package.json and bun.lock. Needs Bun.
# OpenUI can report usage to its maker. Its install script stays off, and the first line of
# deps.mjs switches off the rest.
set -eu
cd "$(dirname "${BASH_SOURCE[0]}")"
work="$(mktemp -d "${TMPDIR:-/tmp}/canvas-vendor.XXXXXX")"
trap 'rm -rf "$work"' EXIT
cp package.json entry.mjs "$work/"
[ ! -f bun.lock ] || cp bun.lock "$work/"
(
  cd "$work"
  if [ -f bun.lock ]; then bun install --frozen-lockfile --ignore-scripts; else bun install --ignore-scripts; fi
  # web-worker is only needed when elkjs runs in a separate thread, which canvas does not ask for.
  node node_modules/esbuild/bin/esbuild entry.mjs --bundle --minify --platform=node --format=esm \
    --external:web-worker --legal-comments=none --outfile=deps.mjs \
    --banner:js="import { createRequire } from 'node:module'; const require = createRequire(import.meta.url); process.env.OPENUI_TELEMETRY_DISABLED = '1';"
  for package in @openuidev/lang-core zod elkjs @fontsource-variable/geist @fontsource-variable/jetbrains-mono; do
    version="$(node -p "require('./node_modules/$package/package.json').version")"
    printf '%s %s\nhttps://www.npmjs.com/package/%s\n\n' "$package" "$version" "$package"
    cat "node_modules/$package"/LICENSE*
    printf '\n\n'
  done > LICENSES
)
cp "$work/bun.lock" "$work/deps.mjs" "$work/LICENSES" .
cp "$work/node_modules/@fontsource-variable/jetbrains-mono/files/jetbrains-mono-latin-wght-normal.woff2" mono.woff2
cp "$work/node_modules/@fontsource-variable/geist/files/geist-latin-wght-normal.woff2" sans.woff2
ls -l deps.mjs mono.woff2 sans.woff2
