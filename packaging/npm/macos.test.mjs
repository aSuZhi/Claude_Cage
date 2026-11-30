import assert from 'node:assert/strict';
import { lstat, mkdir, mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import { findInstallation, installRelease, upgradeExisting } from './macos.mjs';

import { installRelease as installWindows } from './windows.mjs';
import { installRelease as installLinux } from './linux.mjs';

test('platform installer and upgrade exports reject before consulting the OS or artifacts', async () => {
  for (const operation of [installWindows, installLinux, installRelease, upgradeExisting]) {
    await assert.rejects(operation(), /已关闭宿主安装及更新/);
  }
});

test('an unverified local app cannot trigger a parallel installation', { skip: process.platform !== 'darwin' }, async t => {
  if (await lstat('/Applications/Cage.app').catch(() => null)) return t.skip('system-wide Cage can take precedence');
  const home = await mkdtemp(join(tmpdir(), 'cage-npm-existing-'));
  const before = { home: process.env.HOME, path: process.env.PATH };
  try {
    process.env.HOME = home;
    process.env.PATH = '/usr/bin:/bin';
    await mkdir(join(home, 'Applications/Cage.app'), { recursive: true });
    await assert.rejects(findInstallation(), /existing Cage application could not be verified/);
  } finally {
    process.env.HOME = before.home;
    process.env.PATH = before.path;
    await rm(home, { recursive: true, force: true });
  }
});
