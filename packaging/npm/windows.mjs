import { execFile } from 'node:child_process';
import { lstat, readFile, realpath } from 'node:fs/promises';
import { win32 as path } from 'node:path';
import { promisify } from 'node:util';

const run = promisify(execFile);
const appID = 'io.github.lee-xeo.claude-cage.hardened';
const registryLocation = String.raw`
$base = [Microsoft.Win32.RegistryKey]::OpenBaseKey('CurrentUser', 'Registry64')
try {
  $key = $base.OpenSubKey('Software\Microsoft\Windows\CurrentVersion\Uninstall\ClaudeCageHardened')
  if ($key) {
    try { [Console]::Write([string]$key.GetValue('InstallLocation', '')) } finally { $key.Dispose() }
  }
} finally { $base.Dispose() }
`;

async function powershell(script, extraEnv = {}) {
  const root = process.env.SystemRoot;
  if (!root || !path.isAbsolute(root)) throw new Error('Cannot locate Windows PowerShell in the system directory.');
  const exe = path.join(root, 'System32', 'WindowsPowerShell', 'v1.0', 'powershell.exe');
  const preamble = "$ErrorActionPreference = 'Stop'\n$ProgressPreference = 'SilentlyContinue'\n[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)\n";
  // Windows PowerShell can wrap its error stream in CLIXML when its handles
  // are redirected. Use stdout for one structured failure and keep stderr private.
  const onFailure = '\n} catch { [Console]::Out.WriteLine((@{error=$_.Exception.Message} | ConvertTo-Json -Compress)); exit 1 }';
  const command = Buffer.from(preamble + 'try {\n' + script + onFailure, 'utf16le').toString('base64');
  const { stdout } = await run(exe, ['-NoLogo', '-NoProfile', '-NonInteractive', '-EncodedCommand', command], {
    env: { ...process.env, ...extraEnv }, windowsHide: true, maxBuffer: 65536,
  }).catch(error => {
    // execFile includes the entire encoded script in its default error.
    let reason;
    try { reason = JSON.parse(error.stdout).error; } catch { /* The system process could not start. */ }
    throw new Error(typeof reason === 'string' && reason.length ? reason : 'Windows could not complete the Cage installation check.');
  });
  return stdout.trim();
}

export async function findInstallation() {
  const location = await powershell(registryLocation);
  if (!location) return null;
  if (!/^[A-Za-z]:[\\/]/.test(location) || path.parse(location).root === path.normalize(location)) {
    throw new Error('Windows has an invalid Cage installation location. Repair the registered installation.');
  }
  const root = path.normalize(location);
  const cli = path.join(root, 'resources', 'cage.exe');
  const marker = path.join(root, 'Cage.install-id');
  for (const file of [marker, path.join(root, 'Cage.exe'), cli]) {
    if (!(await lstat(file)).isFile() || (await realpath(file)).toLowerCase() !== file.toLowerCase()) {
      throw new Error('The registered Cage installation contains a missing or redirected program. Repair it using the official installer.');
    }
  }
  if ((await readFile(marker, 'utf8')).trim() !== appID) throw new Error('The registered installation does not belong to Cage.');
  return cli;
}

export async function installRelease() {
  throw new Error('此构建已关闭宿主安装及更新');
}
