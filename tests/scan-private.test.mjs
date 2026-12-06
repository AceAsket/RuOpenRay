import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';

function findPowerShell() {
  for (const bin of ['pwsh', 'powershell']) {
    const res = spawnSync(bin, ['-NoProfile', '-Command', '$PSVersionTable.PSVersion.Major'], { encoding: 'utf8' });
    if (res.status === 0) return bin;
  }
  return '';
}

test('scan-private.ps1 succeeds in a clean repo with no Git user.name or user.email configured', (t) => {
  const ps = findPowerShell();
  if (!ps) {
    t.skip('PowerShell (pwsh/powershell) not installed');
    return;
  }

  const repoRoot = path.resolve(import.meta.dirname, '..');
  const scriptPath = path.join(repoRoot, 'scripts', 'scan-private.ps1');
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'ruopenray-scan-private-'));
  const emptyGitConfig = path.join(tmpDir, '.empty-gitconfig');
  fs.writeFileSync(emptyGitConfig, '', 'utf8');

  const cleanEnv = {
    ...process.env,
    GIT_CONFIG_GLOBAL: emptyGitConfig,
    GIT_CONFIG_SYSTEM: emptyGitConfig,
    GIT_CONFIG_NOSYSTEM: '1',
  };
  delete cleanEnv.GIT_AUTHOR_NAME;
  delete cleanEnv.GIT_AUTHOR_EMAIL;
  delete cleanEnv.GIT_COMMITTER_NAME;
  delete cleanEnv.GIT_COMMITTER_EMAIL;

  try {
    const init = spawnSync('git', ['init'], { cwd: tmpDir, env: cleanEnv, encoding: 'utf8' });
    assert.equal(init.status, 0, init.stderr);
    fs.writeFileSync(path.join(tmpDir, 'README.md'), '# Clean test fixture\n', 'utf8');
    const add = spawnSync('git', ['add', 'README.md'], { cwd: tmpDir, env: cleanEnv, encoding: 'utf8' });
    assert.equal(add.status, 0, add.stderr);

    // Confirm Git user.name and user.email are genuinely unset in this clean environment
    const nameCheck = spawnSync('git', ['config', '--get', 'user.name'], { cwd: tmpDir, env: cleanEnv, encoding: 'utf8' });
    const emailCheck = spawnSync('git', ['config', '--get', 'user.email'], { cwd: tmpDir, env: cleanEnv, encoding: 'utf8' });
    assert.notEqual(nameCheck.status, 0);
    assert.notEqual(emailCheck.status, 0);

    const args = ['-NoProfile'];
    if (process.platform === 'win32') args.push('-ExecutionPolicy', 'Bypass');
    args.push('-File', scriptPath);

    const run = spawnSync(ps, args, { cwd: tmpDir, env: cleanEnv, encoding: 'utf8' });
    assert.equal(run.status, 0, `scan-private.ps1 failed without Git identity:\nSTDOUT: ${run.stdout}\nSTDERR: ${run.stderr}`);
    assert.match(run.stdout, /No private server material found/i);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});
