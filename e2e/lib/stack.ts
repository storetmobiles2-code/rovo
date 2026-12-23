/**
 * Access to the production-like stack from Node: its .env, the Compose CLI, the edge, the
 * test-hooks listener and Mailpit. Nothing here talks to the database.
 */
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { request } from 'node:http';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

export const E2E_DIR = join(dirname(fileURLToPath(import.meta.url)), '..');
const ROOT = join(E2E_DIR, '..');
const ENV_FILE = join(ROOT, '.env');

function readEnvFile(): Record<string, string> {
  if (!existsSync(ENV_FILE)) return {};
  const out: Record<string, string> = {};
  for (const line of readFileSync(ENV_FILE, 'utf8').split('\n')) {
    const m = /^([A-Z][A-Z0-9_]*)=(.*)$/.exec(line);
    if (m) out[m[1]!] = m[2]!;
  }
  return out;
}

const file = readEnvFile();
const setting = (name: string, fallback = ''): string =>
  process.env[name] || file[name] || fallback;

const DOMAIN = setting('ROVO_DOMAIN', 'rovo.localhost');
const EDGE_PORT = Number(setting('ROVO_PROD_HTTP_PORT', '80'));
const HOOKS_PORT = Number(setting('ROVO_PROD_TESTHOOKS_PORT', '9191'));
const MAIL_PORT = Number(setting('ROVO_PROD_MAILPIT_UI_PORT', '8025'));

export type App = 'app' | 'restaurant' | 'rider' | 'admin';

/** X-Rovo-Client value each host expects on unsafe requests. */
const CLIENT: Record<App, string> = {
  app: 'customer-web',
  restaurant: 'restaurant-web',
  rider: 'rider-web',
  admin: 'admin-web',
};

const hostOf = (app: App) => `${app}.${DOMAIN}`;
export const urlOf = (app: App) =>
  `http://${hostOf(app)}${EDGE_PORT === 80 ? '' : `:${EDGE_PORT}`}`;

export interface Reply {
  status: number;
  body: string;
}

function send(
  port: number,
  method: string,
  path: string,
  headers: Record<string, string>,
  body?: unknown,
): Promise<Reply> {
  const payload = body === undefined ? undefined : JSON.stringify(body);
  return new Promise((resolve, reject) => {
    const req = request(
      {
        host: '127.0.0.1',
        port,
        method,
        path,
        headers: payload ? { ...headers, 'Content-Type': 'application/json' } : headers,
        timeout: 15_000,
      },
      (res) => {
        const chunks: Buffer[] = [];
        res.on('data', (c: Buffer) => chunks.push(c));
        res.on('end', () =>
          resolve({ status: res.statusCode ?? 0, body: Buffer.concat(chunks).toString('utf8') }),
        );
      },
    );
    req.on('timeout', () => req.destroy(new Error(`${method} ${path}: timed out`)));
    req.on('error', reject);
    req.end(payload);
  });
}

/**
 * A request through the edge to one app host, outside any browser. The host is sent as a header,
 * so this needs neither DNS nor /etc/hosts for *.rovo.localhost.
 */
export function edge(
  app: App,
  method: string,
  path: string,
  opts: { body?: unknown; cookie?: string } = {},
): Promise<Reply> {
  const headers: Record<string, string> = { Host: hostOf(app), 'X-Rovo-Client': CLIENT[app] };
  if (opts.cookie) headers.Cookie = opts.cookie;
  return send(EDGE_PORT, method, `/api/v1${path}`, headers, opts.body);
}

/** The newest login code sent to `phone` (E.164), read from the api process's fake outbox. */
export async function latestOtp(phone: string): Promise<string | null> {
  const r = await send(HOOKS_PORT, 'GET', `/_test/otp?phone=${encodeURIComponent(phone)}`, {
    'X-Rovo-Testhooks-Secret': setting('ROVO_TESTHOOKS_SECRET'),
  });
  if (r.status === 404) return null;
  if (r.status !== 200) throw new Error(`testhooks answered ${r.status}: ${r.body}`);
  return (JSON.parse(r.body) as { code: string }).code;
}

export async function hooksReachable(): Promise<void> {
  try {
    await latestOtp('+910000000000');
  } catch (cause) {
    throw new Error(
      'The test-hooks listener is not reachable, so login codes cannot be read. Start the stack ' +
        'with ROVO_BUILD_TAGS=testhooks and ROVO_PROD_TESTHOOKS_ADDR=:9191 (see e2e/README.md).',
      { cause },
    );
  }
}

/** Runs a one-off `rovo <args>` in the stack, the way an operator would. */
export function rovo(...args: string[]): string {
  return execFileSync(
    'docker',
    [
      'compose',
      '-f',
      join(ROOT, 'deploy/compose/compose.prod.yaml'),
      '--env-file',
      ENV_FILE,
      'run',
      '--rm',
      '--no-deps',
      '-T',
      'migrate',
      ...args,
    ],
    { encoding: 'utf8', stdio: ['ignore', 'pipe', 'inherit'] },
  );
}

/** The text of the newest email to `to`, from Mailpit. */
export async function latestEmail(to: string): Promise<string | null> {
  const q = encodeURIComponent(`to:${to}`);
  const list = await send(MAIL_PORT, 'GET', `/api/v1/search?query=${q}&limit=1`, {});
  if (list.status !== 200) throw new Error(`mailpit answered ${list.status}`);
  const id = (JSON.parse(list.body) as { messages: { ID: string }[] }).messages[0]?.ID;
  if (!id) return null;
  const msg = await send(MAIL_PORT, 'GET', `/api/v1/message/${id}`, {});
  return (JSON.parse(msg.body) as { Text: string }).Text;
}
