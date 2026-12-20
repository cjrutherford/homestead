import { spawn } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

export const OWNER = { username: 'owner', password: 'e2e-owner-password-1' };

const port = process.env['HOMESTEAD_E2E_PORT'] ?? '18480';
const base = `http://127.0.0.1:${port}`;

async function until<T>(what: string, fn: () => Promise<T | undefined>, ms = 30_000): Promise<T> {
  const end = Date.now() + ms;
  let last: unknown;
  while (Date.now() < end) {
    try {
      const v = await fn();
      if (v !== undefined) return v;
    } catch (e) {
      last = e;
    }
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error(`timed out waiting for ${what}: ${String(last ?? '')}`);
}

async function post(path: string, body: unknown): Promise<Response> {
  return fetch(base + path, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body),
  });
}

// A fresh owner is sent to /setup until every walkthrough step is done or
// skipped (the apps page and admin pages gate on it). Skip them the way the
// "Skip this step" buttons do, so the specs reach the pages under test.
async function skipSetupWalkthrough(cookie: string): Promise<void> {
  const csrf = /(?:^|; )homestead_csrf=([^;]*)/.exec(cookie)?.[1] ?? '';
  const headers = { 'content-type': 'application/json', cookie, 'x-csrf-token': csrf };
  const res = await fetch(`${base}/api/v1/setup`, { headers });
  if (!res.ok) throw new Error(`setup status failed: ${res.status}`);
  const body = (await res.json()) as { steps: { name: string; state: string }[] };
  for (const step of body.steps.filter((s) => s.state === 'pending')) {
    const r = await fetch(`${base}/api/v1/setup/steps/${step.name}`, {
      method: 'PUT',
      headers,
      body: JSON.stringify({ state: 'skipped' }),
    });
    if (!r.ok) throw new Error(`skip ${step.name} failed: ${r.status} ${await r.text()}`);
  }
}

// Starts a prebuilt homestead-server in a temp state dir, claims the
// appliance and creates the owner over the same API the CLI uses, then
// returns the teardown. Docker is never reached: DOCKER_HOST points at a
// socket that does not exist.
export default async function globalSetup(): Promise<() => Promise<void>> {
  const bin = resolve(process.env['HOMESTEAD_E2E_SERVER'] ?? '../bin/homestead-server-e2e');
  if (!existsSync(bin)) throw new Error(`server binary not found: ${bin} (run make dashboard-e2e)`);
  const dir = mkdtempSync(join(tmpdir(), 'homestead-e2e-'));
  const catalog = resolve(process.env['HOMESTEAD_E2E_CATALOG'] ?? '../catalog');
  const tokenFile = join(dir, 'claim-token');
  const child = spawn(
    bin,
    [
      '--listen', `127.0.0.1:${port}`,
      '--data-dir', dir,
      '--config', join(dir, 'desired.yaml'),
      '--socket', join(dir, 'recovery.sock'),
      '--catalog-dir', catalog,
      '--claim-token-file', tokenFile,
    ],
    {
      stdio: ['ignore', 'pipe', 'pipe'],
      env: { PATH: process.env['PATH'] ?? '', HOME: dir, DOCKER_HOST: `unix://${join(dir, 'no-docker.sock')}` },
    },
  );
  let log = '';
  child.stdout.on('data', (d) => (log += d));
  child.stderr.on('data', (d) => (log += d));
  let exited = false;
  child.on('exit', () => (exited = true));

  const teardown = async () => {
    if (!exited) {
      child.kill('SIGTERM');
      await until('server exit', async () => (exited ? true : undefined), 10_000).catch(() => child.kill('SIGKILL'));
    }
    rmSync(dir, { recursive: true, force: true });
  };

  try {
    await until('healthz', async () => {
      if (exited) throw new Error(`server exited early:\n${log.slice(-1500)}`);
      return (await fetch(`${base}/healthz`)).ok ? true : undefined;
    });
    const token = await until('claim token', async () => {
      const t = existsSync(tokenFile) ? readFileSync(tokenFile, 'utf8').split('\n')[0].trim() : '';
      return t || undefined;
    });
    const claimed = await post('/api/v1/claim', { token });
    if (!claimed.ok) throw new Error(`claim failed: ${claimed.status} ${await claimed.text()}`);
    const setup = await post('/api/v1/admins/setup', OWNER);
    if (setup.status !== 201) throw new Error(`owner setup failed: ${setup.status} ${await setup.text()}`);
    await skipSetupWalkthrough(setup.headers.getSetCookie().map((c) => c.split(';')[0]).join('; '));
  } catch (e) {
    await teardown();
    throw e;
  }
  return teardown;
}
