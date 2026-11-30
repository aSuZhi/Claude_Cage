import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { nativeCommand } from './launcher.mjs';

const source = path => readFile(new URL(path, import.meta.url), 'utf8');

test('Windows installer, application profiles and instance channels identify the hardened build', async () => {
  const [installer, backend, program, updates] = await Promise.all([
    source('../windows/Cage.nsi'), source('../../desktop/windows/Backend.cs'),
    source('../../desktop/windows/Program.cs'), source('../../desktop/windows/CliUpdatePipe.cs'),
  ]);
  assert.match(installer, /InstallDir "\$LOCALAPPDATA\\Programs\\CageHardened"/);
  assert.match(installer, /StrCpy \$INSTDIR "D:\\CageHardened"/);
  assert.doesNotMatch(installer, /StrCpy \$INSTDIR "D:\\Cage"/);
  assert.match(backend, /"\.claude-cage-hardened"/);
  assert.equal((program.match(/Local\\CageHardened-/g) || []).length, 2);
  assert.equal((program.match(/"CageHardened-" \+ key/g) || []).length, 2);
  assert.equal((updates.match(/"CageHardened-Update-"/g) || []).length, 2);
});

test('offline update help describes only the disabled update check', async t => {
  const log = t.mock.method(console, 'log', () => {});
  await nativeCommand('1.0.0', {}, ['update', '--help']);
  assert.match(log.mock.calls[0].arguments[0], /--check/);
  assert.doesNotMatch(log.mock.calls[0].arguments[0], /--yes|Confirm installation/);
  assert.doesNotMatch(await source('../../docs/guide/mobile.md'), /43\.142\.88\.90/);
});
