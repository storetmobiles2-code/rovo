import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { randomBytes } from 'node:crypto';
import { dirname, join } from 'node:path';
import { E2E_DIR, edge, latestEmail, rovo } from './stack';
import { freshTotp } from './totp';

export interface AdminAccount {
  email: string;
  password: string;
  totpSecret: string;
  /** Last TOTP time step this suite used; the server refuses a step twice. */
  usedStep: number;
}

const STATE = join(E2E_DIR, '.state/admin.json');

export const loadAdmin = () => JSON.parse(readFileSync(STATE, 'utf8')) as AdminAccount;

export function saveAdmin(a: AdminAccount) {
  mkdirSync(dirname(STATE), { recursive: true });
  writeFileSync(STATE, JSON.stringify(a), { mode: 0o600 });
}

/** True when an earlier run on this same stack left an account whose password still works. */
async function savedAdminWorks(): Promise<boolean> {
  if (!existsSync(STATE)) return false;
  const { email, password } = loadAdmin();
  const r = await edge('admin', 'POST', '/auth/admin/login', { body: { email, password } });
  return r.status === 200;
}

/**
 * Creates the first super admin the way production does: `rovo admin bootstrap` emails a setup
 * link, and the link's token sets the password and enrols the authenticator.
 *
 * KNOWN GAP: the emailed link opens /setup on the admin host, and the admin app has no such
 * screen yet. The two setup calls are therefore made straight to the API here. Replace them with
 * the screen once it exists; everything after this point signs in through the real login page.
 */
export async function ensureAdmin(): Promise<void> {
  if (await savedAdminWorks()) return;
  const email = 'e2e-admin@rovo.example';
  try {
    rovo('admin', 'bootstrap', '--email', email, '--name', 'E2E Admin');
  } catch (cause) {
    throw new Error(
      'Could not bootstrap the admin. If this stack was seeded or used before, its super admin ' +
        'already exists: wipe it with `make prod-down DOWN_ARGS=-v` and start again.',
      { cause },
    );
  }

  let token: string | undefined;
  for (let i = 0; i < 20 && !token; i++) {
    token = /#token=(\S+)/.exec((await latestEmail(email)) ?? '')?.[1];
    if (!token) await new Promise((r) => setTimeout(r, 500));
  }
  if (!token) throw new Error('The admin setup email did not arrive in Mailpit.');

  const start = await edge('admin', 'POST', '/auth/admin/setup/start', { body: { token } });
  if (start.status !== 200) throw new Error(`setup/start: ${start.status} ${start.body}`);
  const { totpSecret } = JSON.parse(start.body) as { totpSecret: string };

  const password = `Golden-${randomBytes(12).toString('hex')}`;
  const { code, step } = await freshTotp(totpSecret, 0);
  const done = await edge('admin', 'POST', '/auth/admin/setup/complete', {
    body: { token, password, totp: code },
  });
  if (done.status !== 200) throw new Error(`setup/complete: ${done.status} ${done.body}`);
  saveAdmin({ email, password, totpSecret, usedStep: step });
}
