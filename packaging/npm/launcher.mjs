import { execFile, spawn } from 'node:child_process';
import { constants } from 'node:os';
import { isAbsolute } from 'node:path';
import { promisify } from 'node:util';
import { compareVersions, parseVersion } from './version.mjs';

const run = promisify(execFile);
// Prereleases of 0.2.2 can carry this CLI. Older release lines forward
// unfamiliar words to Claude and must never see the user's arguments.
const cliFloor = '0.2.2-0';
const updateUsage = 'Usage: cage update [--check] [--yes]';
const installationGuide = 'https://claude-cage.com/docs/installation/';
// These commands were already handled by Cage in the first 0.2.2 previews.
// Other first words may be account names and must never reach their Claude fallback.
const legacyManagement = new Set([
  'version', '--version', '-V', 'licenses', 'agent', 'start', 'status', 'up', 'login', 'stop', 'restart',
  'serve', 'desktop', 'install-cli', 'init', 'setup', 'check', 'doctor', 'run', 'shell', 'access', 'name',
  'list', 'info', 'proxy-start', 'proxy-stop', 'update-tools', 'guest-os', 'vm-start', 'hostagent',
  'container-runtime', 'container-configure', 'container-install-script', 'container-network', 'container-tap',
  'server-entry', 'diagnostic-event', 'diagnostics', 'log-relay', 'app-update', 'prepare-update', 'serve-desktop',
  'clipboard-files', 'upload-files', 'browser-file', 'desktop-file', 'share-project', 'interface-language',
  'verify-web-assets', 'verify-vm-assets',
]);

function showLauncherHelp() {
  console.log(`Cage npm launcher
  cage claude [args...]  Run Claude Code with the default CLI account.
  cage <name> [args...]  Use a named Claude account for this invocation.
  cage account list      List account numbers, IDs, names and Claude email addresses.
  cage account rename 03 sarah   Name account 03 so you can run cage sarah.
  cage login             Sign in to Claude in the Cage browser.
  cage start | up | stop | restart | status   Manage the local environment.
  cage version           Print the installed local Cage version.
  cage update --check    Show the disabled host update policy.
  Installation guide: ${installationGuide}`);
}

async function installedVersion(executable) {
  if (!isAbsolute(executable)) throw new Error('Cage returned an invalid installation path.');
  const { stdout } = await run(executable, ['version'], { timeout: 12000, maxBuffer: 4096, windowsHide: true });
  const version = stdout.trim();
  parseVersion(version);
  return version;
}

async function nativeCapabilities(executable, version) {
  if (!parseVersion(version).prerelease.length) return { update: true, accounts: true };
  // Preview builds of the same version can implement different command sets.
  // Query the native help with a fixed argument, before giving it any user input.
  const { stdout } = await run(executable, ['help'], { timeout: 12000, maxBuffer: 256 * 1024, windowsHide: true });
  return {
    help: stdout,
    update: /^cage[ \t]+update[ \t]+[^\r\n]*--check\b/m.test(stdout),
    accounts: /^cage[ \t]+claude[ \t]+\[args\.\.\.\](?=[ \t\r]|$)/m.test(stdout) &&
      /^cage[ \t]+<name>[ \t]+\[args\.\.\.\](?=[ \t\r]|$)/m.test(stdout),
  };
}

async function nativeHelp(adapter) {
  const executable = await adapter.findInstallation();
  if (!executable) return null;
  const version = await installedVersion(executable);
  if (compareVersions(version, cliFloor) < 0) return null;
  const capabilities = await nativeCapabilities(executable, version);
  return capabilities.accounts ? { executable, help: capabilities.help } : null;
}

function accountRoutingRequired(installed) {
  return new Error(`Cage ${installed} 尚未支持按名称选择 Claude 账号。请在 Cage 工作台更新应用，再重试。`);
}

export async function nativeCommand(version, adapter, args = []) {
  const first = args[0];
  const update = first === 'update';
  if (update && args.length === 2 && ['-h', '--help'].includes(args[1])) {
    console.log(`${updateUsage}\n  --check  Show the disabled host update policy.\n  --yes    Confirm installation.`);
    return null;
  }
  if (update && args.slice(1).some(arg => !['--check', '--yes', '-y'].includes(arg))) {
    throw Object.assign(new Error(updateUsage), { exitCode: 2 });
  }
  if (args.length === 0 || ['--help', '-h', 'help'].includes(first)) {
    // Built-in help also works when an installation cannot be verified or read.
    const native = await nativeHelp(adapter).catch(() => null);
    if (!native) showLauncherHelp();
    else if (native.help !== undefined) process.stdout.write(native.help);
    else return native.executable;
    return null;
  }
  if (update || first === 'app-update') {
    if (update && args.includes('--check')) { console.log('此构建已关闭宿主应用更新'); return null; }
    throw new Error('此构建已关闭宿主应用更新');
  }
  const debugHostAgent = first === '--debug' && args.find(arg => arg !== '--debug') === 'hostagent';
  if (!first || /\s/u.test(first) || (first.startsWith('-') && !legacyManagement.has(first) && !debugHostAgent)) {
    throw Object.assign(new Error('请用 cage claude [args...] 传入提示词或 Claude Code 参数，或用 cage <name> [args...] 为本次调用选择账号。'), { exitCode: 2 });
  }
  const accounts = !update && !legacyManagement.has(first) && !debugHostAgent;
  const existing = await adapter.findInstallation();
  if (!existing) throw new Error('请先安装经过审核的本地 Cage 构建。');
  const installed = await installedVersion(existing);
  if (compareVersions(installed, cliFloor) < 0 || compareVersions(installed, version) < 0) {
    throw new Error('请先手动安装所需版本的本地 Cage 构建。');
  }
  if (accounts && !(await nativeCapabilities(existing, installed)).accounts) throw accountRoutingRequired(installed);
  return existing;
}

export async function runNative(executable, args) {
  if (process.platform !== 'win32' && typeof process.execve === 'function') {
    process.execve(executable, [executable, ...args], process.env);
  }
  // Node 20 and Windows have no execve. Inherit the original handles so the
  // native CLI keeps its console, pipes and current project directory.
  const child = spawn(executable, args, { stdio: 'inherit' });
  const signals = process.platform === 'win32' ? ['SIGINT', 'SIGTERM', 'SIGBREAK'] : ['SIGINT', 'SIGTERM', 'SIGHUP'];
  const handlers = new Map();
  for (const signal of signals) {
    const handler = () => {
      // An interactive terminal already sends Ctrl+C to the foreground group.
      if ((signal === 'SIGINT' || signal === 'SIGBREAK') && process.stdin.isTTY) return;
      try { child.kill(signal); } catch { /* Windows may already have delivered the console event. */ }
    };
    handlers.set(signal, handler);
    process.on(signal, handler);
  }
  try {
    const [code, signal] = await new Promise((resolve, reject) => {
      child.once('error', reject);
      child.once('exit', (code, signal) => resolve([code, signal]));
    });
    if (signal && process.platform !== 'win32') {
      for (const [name, handler] of handlers) process.off(name, handler);
      process.kill(process.pid, signal);
    }
    return code ?? 128 + (constants.signals[signal] ?? 1);
  } finally {
    for (const [name, handler] of handlers) process.off(name, handler);
  }
}
