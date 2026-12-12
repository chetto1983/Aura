// Makes the web tooling run on Windows over a node_modules that npm installed in WSL.
//
// npm installs one platform's native packages and, on Linux, links the commands in .bin as
// symlinks Windows cannot run, so there `npm run lint` failed with "oxlint is not recognized".
// This adds what Windows lacks beside the Linux files, which keep working: every win32-x64
// package the lockfile names, at its version and checked against its integrity, and a .cmd for
// each command of a direct dependency. A run with nothing to add only reads. `npm ci` removes
// what it added: `npm run windows:tooling`, or a push from Windows, puts it back.
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { basename, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('..', import.meta.url));
const readJSON = (...path) => JSON.parse(readFileSync(join(root, ...path), 'utf8'));

async function addPackage(path, { version, resolved, integrity }) {
  const response = await fetch(resolved);
  if (!response.ok) throw new Error(`${resolved}: HTTP ${response.status}`);
  const archive = Buffer.from(await response.arrayBuffer());
  const digest = `sha512-${createHash('sha512').update(archive).digest('base64')}`;
  if (digest !== integrity) throw new Error(`${path}@${version}: integrity mismatch`);

  const target = join(root, path);
  const staging = `${target}.partial`;
  rmSync(staging, { recursive: true, force: true });
  mkdirSync(staging, { recursive: true });
  // Windows' own tar: the GNU tar Git Bash puts first on PATH reads "D:" as a remote host.
  const tar = join(process.env.SystemRoot, 'System32', 'tar.exe');
  execFileSync(tar, ['-xzf', '-', '-C', staging, '--strip-components=1'], { input: archive });
  rmSync(target, { recursive: true, force: true });
  renameSync(staging, target);
  console.log(`windows-tooling: added ${path}@${version}`);
}

function addCommands(name) {
  if (!existsSync(join(root, 'node_modules', name, 'package.json'))) return;
  const { bin = {} } = readJSON('node_modules', name, 'package.json');
  const commands = typeof bin === 'string' ? { [basename(name)]: bin } : bin;
  for (const [command, file] of Object.entries(commands)) {
    const shim = join(root, 'node_modules', '.bin', `${command}.cmd`);
    if (existsSync(shim)) continue;
    writeFileSync(shim, `@node "%~dp0..\\${join(name, file)}" %*\r\n`);
  }
}

if (process.platform === 'win32') {
  for (const [path, entry] of Object.entries(readJSON('package-lock.json').packages)) {
    if (!entry.os?.includes('win32') || !entry.cpu?.includes('x64')) continue;
    const present = existsSync(join(root, path, 'package.json'));
    if (present && readJSON(path, 'package.json').version === entry.version) continue;
    await addPackage(path, entry);
  }
  const { dependencies, devDependencies } = readJSON('package.json');
  for (const name of Object.keys({ ...dependencies, ...devDependencies })) addCommands(name);
}
