import { execFile } from 'node:child_process';
import { lstat, realpath } from 'node:fs/promises';
import { homedir } from 'node:os';
import { dirname, isAbsolute, join } from 'node:path';
import { promisify } from 'node:util';

const run = promisify(execFile);
const bundleID = 'io.github.lee-xeo.claude-cage';
const publisher = 'anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "WBR2J2NFHN"';
const bundleRequirement = publisher + ' and identifier "' + bundleID + '"';
const cliPath = bundle => join(bundle, 'Contents', 'Resources', 'cage');
const tools = { timeout: 180000, maxBuffer: 1024 * 1024, encoding: 'utf8' };

async function verifyBundle(bundle) {
  const cli = cliPath(bundle);
  if (await realpath(cli) !== cli) throw new Error('The Cage CLI must be inside its signed application.');
  await run('/usr/bin/codesign', ['--verify', '--deep', '--strict', '-R=' + bundleRequirement, bundle], tools);
  return cli;
}

export async function findInstallation() {
  const candidates = new Set();
  for (const directory of [...(process.env.PATH || '').split(':'), join(homedir(), '.local', 'bin')]) {
    if (!isAbsolute(directory)) continue;
    const executable = await realpath(join(directory, 'cage')).catch(() => null);
    if (!executable) continue;
    const bundle = dirname(dirname(dirname(executable)));
    if (bundle.endsWith('.app') && cliPath(bundle) === executable) candidates.add(bundle);
  }
  for (const bundle of [join(homedir(), 'Applications', 'Cage.app'), '/Applications/Cage.app']) {
    const info = await lstat(bundle).catch(error => { if (error.code !== 'ENOENT') throw error; return null; });
    if (info) candidates.add(await realpath(bundle).catch(() => bundle));
  }
  for (const bundle of candidates) {
    try { return await verifyBundle(bundle); } catch { /* Try the next installation. */ }
  }
  if (candidates.size) throw new Error('An existing Cage application could not be verified. Check its Developer ID or update it from its workbench before retrying.');
  return null;
}

export async function upgradeExisting() {
  throw new Error('此构建已关闭宿主安装及更新');
}

export async function installRelease() {
  throw new Error('此构建已关闭宿主安装及更新');
}
