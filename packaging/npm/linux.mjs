import { spawn } from 'node:child_process';
import { lstat, realpath } from 'node:fs/promises';

const cli = '/usr/lib/claude-cage/cage';

// Privileged commands are fixed system programs. sudo prompts on the terminal,
// independently of Claude's stdin. No npm file ever runs as root.
function system(executable, args, { root = false, capture = false } = {}) {
  if (root && process.getuid() !== 0) {
    args = ['--', executable, ...args];
    executable = '/usr/bin/sudo';
  }
  return new Promise((resolve, reject) => {
    const child = spawn(executable, args, {
      cwd: '/', env: { PATH: '/usr/sbin:/usr/bin:/sbin:/bin', LC_ALL: 'C', TERM: process.env.TERM || 'dumb' },
      stdio: ['ignore', capture ? 'pipe' : process.stderr, process.stderr],
    });
    let output = '';
    if (capture) {
      child.stdout.setEncoding('utf8');
      child.stdout.on('data', data => {
        output += data;
        if (output.length > 16384) child.kill();
      });
    }
    child.once('error', reject);
    child.once('close', (code, signal) => {
      if (code === 0) resolve(output.trim());
      else reject(new Error(`${executable} ended with ${signal || code}. See the system diagnostic above.`));
    });
  });
}

export async function findInstallation() {
  let info;
  try { info = await lstat(cli); }
  catch (error) { if (error.code === 'ENOENT') return null; throw error; }
  const directory = await lstat('/usr/lib/claude-cage');
  if (!info.isFile() || info.uid !== 0 || (info.mode & 0o022) || !(info.mode & 0o111) ||
      !directory.isDirectory() || directory.uid !== 0 || (directory.mode & 0o022) || await realpath(cli) !== cli) {
    throw new Error('Check the ownership and permissions of the system Cage installation.');
  }
  const owner = await system('/usr/bin/dpkg-query', ['--search', cli], { capture: true });
  const state = await system('/usr/bin/dpkg-query', ['--show', '--showformat=${db:Status-Status} ${Architecture}', 'claude-cage'], { capture: true });
  if (owner !== 'claude-cage: ' + cli || state !== 'installed amd64') {
    throw new Error('The Cage executable does not belong to an installed claude-cage amd64 system package.');
  }
  return cli;
}

export async function installRelease() {
  throw new Error('此构建已关闭宿主安装及更新');
}
