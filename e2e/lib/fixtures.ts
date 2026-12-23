import { type Page, test as base } from '@playwright/test';
import { newCustomer, openAdmin, openDesktop, openOwner, openPhone, openRider } from './actors';

interface TestFixtures {
  /** A new customer, signed in, with a delivery area picked. */
  customer: Page;
}

/**
 * The outlet's owner, the rider and the admin sign in once and keep their app open, as they do in
 * real life. It also keeps the suite inside the login rate limits.
 */
interface WorkerFixtures {
  owner: Page;
  rider: Page;
  admin: Page;
}

export const test = base.extend<TestFixtures, WorkerFixtures>({
  // Depends on the owner: signing them in is what opens the outlet round the clock.
  customer: async ({ browser, owner: _open }, use) => {
    const context = await openPhone(browser);
    await use(await newCustomer(context));
    await context.close();
  },
  owner: [
    async ({ browser }, use) => {
      const context = await openPhone(browser);
      await use(await openOwner(context));
      await context.close();
    },
    { scope: 'worker', timeout: 120_000 },
  ],
  rider: [
    async ({ browser }, use) => {
      const context = await openPhone(browser);
      await use(await openRider(context));
      await context.close();
    },
    { scope: 'worker', timeout: 120_000 },
  ],
  admin: [
    async ({ browser }, use) => {
      const context = await openDesktop(browser);
      await use(await openAdmin(context));
      await context.close();
    },
    { scope: 'worker', timeout: 120_000 },
  ],
});

export { expect } from '@playwright/test';
