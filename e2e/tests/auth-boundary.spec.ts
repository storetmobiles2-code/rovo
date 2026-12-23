import type { Page } from '@playwright/test';
import { expect, test } from '../lib/fixtures';
import { edge, urlOf } from '../lib/stack';

const ADMIN = ['/admin/orders?view=LIVE', '/admin/riders', '/admin/deliveries'];
const PARTNER = ['/partner/restaurants'];
const REFUSED = [401, 403, 404];

/** A GET from inside the page, with its own cookies, like code running in the app would send. */
const statusFromPage = (page: Page, path: string) =>
  page.evaluate(async (p) => (await fetch(`/api/v1${p}`)).status, path);

/** The session cookies of one app host as a Cookie header. */
async function cookieHeader(page: Page, app: 'app' | 'restaurant' | 'admin'): Promise<string> {
  const cookies = await page.context().cookies(urlOf(app));
  return cookies.map((c) => `${c.name}=${c.value}`).join('; ');
}

test('a customer session cannot use admin or partner APIs', async ({ customer, owner, admin }) => {
  // Control: the same requests work for the people they are meant for, so a refusal below is
  // about the session and not a wrong path.
  for (const path of ADMIN) expect(await statusFromPage(admin, path), path).toBe(200);
  for (const path of PARTNER) expect(await statusFromPage(owner, path), path).toBe(200);
  expect(await statusFromPage(customer, '/me')).toBe(200);

  await test.step('through the customer host', async () => {
    for (const path of [...ADMIN, ...PARTNER]) {
      expect(REFUSED, path).toContain(await statusFromPage(customer, path));
    }
  });

  await test.step('with the customer cookies replayed on the other hosts', async () => {
    const cookie = await cookieHeader(customer, 'app');
    expect(cookie, 'the customer is signed in').toContain('rovo_at');
    expect((await edge('app', 'GET', '/me', { cookie })).status).toBe(200);
    for (const path of ADMIN) {
      expect((await edge('admin', 'GET', path, { cookie })).status, path).toBe(401);
    }
    for (const path of PARTNER) {
      expect((await edge('restaurant', 'GET', path, { cookie })).status, path).toBe(401);
    }
  });

  await test.step('and the browser does not share the session between apps', async () => {
    const page = await customer.context().newPage();
    await page.goto(`${urlOf('admin')}/orders`);
    await expect(page.getByTestId('login-credentials-form')).toBeVisible();
    await page.close();
  });
});

test('requests without a session are refused', async () => {
  for (const path of ADMIN) expect((await edge('admin', 'GET', path)).status, path).toBe(401);
  for (const path of PARTNER) {
    expect((await edge('restaurant', 'GET', path)).status, path).toBe(401);
  }
  expect((await edge('rider', 'GET', '/rider/me')).status).toBe(401);
});
