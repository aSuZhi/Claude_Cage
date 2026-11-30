#!/usr/bin/env node
import { createHash, randomUUID } from 'node:crypto';
import { readFile, rename, rm, writeFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';

const registry = 'https://registry.npmjs.org/';
const lock = new URL('../internal/cage/tool-versions.env', import.meta.url);
const names = { MAIN: 'claude-code', AMD64: 'claude-code-linux-x64', ARM64: 'claude-code-linux-arm64' };

async function download(url, request) {
  const result = await request(url, {redirect: 'error', signal: AbortSignal.timeout(180000)});
  if (!result.ok) throw new Error('Registry returned HTTP ' + result.status);
  return result;
}

export async function pinClaude(version, destination = lock, request = fetch) {
  if (!/^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(version ?? ''))
    throw new Error('Usage: node scripts/pin-claude-version.mjs <exact X.Y.Z>');
  const updates = { CAGE_CLAUDE_VERSION: version };
  for (const [key, short] of Object.entries(names)) {
    const name = '@anthropic-ai/' + short;
    const meta = await (await download(registry + name + '/' + version, request)).json();
    const url = registry + name + '/-/' + short + '-' + version + '.tgz';
    if (meta.name !== name || meta.version !== version || meta.dist?.tarball !== url ||
        !/^sha512-[A-Za-z0-9+/]{86}==$/.test(meta.dist?.integrity ?? ''))
      throw new Error('Missing or unexpected exact package metadata for ' + name);
    if (key === 'MAIN' && [names.AMD64, names.ARM64].some(n => meta.optionalDependencies?.['@anthropic-ai/' + n] !== version))
      throw new Error('Main package does not select both exact architecture packages');
    const hash = createHash('sha512');
    for await (const bytes of (await download(url, request)).body) hash.update(bytes);
    const digest = hash.digest();
    if ('sha512-' + digest.toString('base64') !== meta.dist.integrity)
      throw new Error('Registry tarball SHA-512 mismatch for ' + name);
    updates['CAGE_CLAUDE_' + key + '_SHA512'] = digest.toString('hex');
  }
  let contents = await readFile(destination, 'utf8');
  for (const [key, value] of Object.entries(updates)) {
    const row = new RegExp('^' + key + '=.*$', 'gm');
    if ([...contents.matchAll(row)].length !== 1) throw new Error('Unexpected lock structure: ' + key);
    contents = contents.replace(row, key + '=' + value);
  }
  const stage = new URL('./.claude-pin-' + randomUUID(), destination);
  try {
    await writeFile(stage, contents, {flag: 'wx'});
    await rename(stage, destination);
  } finally { await rm(stage, {force: true}); }
}

if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
  try {
    if (process.argv.length !== 3) throw new Error('Usage: node scripts/pin-claude-version.mjs <exact X.Y.Z>');
    await pinClaude(process.argv[2]);
    console.log('Locked Claude Code ' + process.argv[2] + ' and verified all three tarballs.');
  } catch (err) { console.error(err.message); process.exitCode = 1; }
}
