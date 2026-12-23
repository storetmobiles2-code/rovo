/** What each person does in their own app, through the screens they really use. */
import { type Browser, type BrowserContext, devices, expect, type Page } from '@playwright/test';
import { loadAdmin, saveAdmin } from './admin-account';
import { type App, latestOtp, urlOf } from './stack';
import { freshTotp } from './totp';

/** Seeded demo data (backend/internal/seed/data.go). */
export const OUTLET = { name: 'Demo Biryani House', ownerPhone: '9999900011' };
export const RIDER = { name: 'Demo Rider Ravi', phone: '9999900021' };
const OUTLET_POSITION = { latitude: 16.7488, longitude: 78.0035 };
const AREA = 'New Town';

/** Polling screens: the slowest one involved refreshes every 20 s. */
const POLL = { timeout: 60_000 };

/** A phone for the customer, restaurant and rider apps. */
export async function openPhone(browser: Browser): Promise<BrowserContext> {
  const context = await browser.newContext({
    ...devices['Pixel 7'],
    locale: 'en-IN',
    timezoneId: 'Asia/Kolkata',
    permissions: ['geolocation'],
    geolocation: OUTLET_POSITION,
  });
  // Map tiles come from a public server. The tests must not depend on it, and the address form
  // has a supported fallback for a map that does not load.
  await context.route('https://tiles.openfreemap.org/**', (r) => r.abort());
  return context;
}

export async function openDesktop(browser: Browser): Promise<BrowserContext> {
  return browser.newContext({
    ...devices['Desktop Chrome'],
    locale: 'en-IN',
    timezoneId: 'Asia/Kolkata',
  });
}

/** Phone + one-time code, on the shared login screen of the three phone apps. */
async function signInWithPhone(page: Page, app: App, phone: string) {
  const before = await latestOtp(`+91${phone}`);
  await page.goto(`${urlOf(app)}/login`);
  await page.getByLabel('Mobile number').fill(phone);
  await page.getByTestId('login-request-otp').click();
  await expect(page.getByTestId('login-otp-form')).toBeVisible();
  let code: string | null = null;
  await expect
    .poll(async () => (code = await latestOtp(`+91${phone}`)), {
      message: `a new login code for ${app}`,
    })
    .not.toBe(before);
  // The sixth digit submits the form.
  await page.getByLabel('6-digit code').fill(code!);
  await expect(page.getByTestId('login-otp-form')).toBeHidden();
}

// --- customer ---------------------------------------------------------------

/** An Indian mobile number no earlier test has used, outside the seeded 99999 000xx range. */
const newMobile = () => `8${String(Math.floor(Math.random() * 1e9)).padStart(9, '0')}`;

/** Signs a new customer in and picks a delivery area from the list. */
export async function newCustomer(context: BrowserContext): Promise<Page> {
  const page = await context.newPage();
  await signInWithPhone(page, 'app', newMobile());
  await page.getByTestId('home-set-location').click();
  await page.getByTestId('location-search').fill(AREA);
  await page.getByTestId('location-areas').getByRole('button', { name: AREA }).click();
  await expect(page.getByTestId('home-location')).toContainText(AREA);
  return page;
}

export interface PlacedOrder {
  code: string;
  /** The bill total as the customer saw it, for example "₹332". */
  total: string;
}

/** Restaurant → two dishes → cart → new address → cash on delivery → placed. */
export async function placeOrder(page: Page): Promise<PlacedOrder> {
  await page.getByTestId('restaurant-list').getByRole('link', { name: OUTLET.name }).click();
  await expect(page.getByTestId('restaurant-screen')).toBeVisible();

  // One dish with a size to choose, one that goes straight to the cart.
  await page.getByRole('button', { name: 'Add Chicken Dum Biryani' }).click();
  await expect(page.getByTestId('item-sheet')).toBeVisible();
  await page.getByTestId('item-sheet-add').click();
  await expect(page.getByTestId('item-sheet')).toBeHidden();
  await page.getByRole('button', { name: 'Add Butter Naan' }).click();
  await page.getByTestId('cart-bar').click();

  await expect(page.getByTestId('cart-lines').getByRole('listitem')).toHaveCount(2);
  await page.getByRole('button', { name: 'Add delivery address' }).click();
  await expect(page.getByTestId('address-new-screen')).toBeVisible();
  await expect(page.getByTestId('address-pin')).toContainText(AREA);
  await page.getByLabel('House or flat number').fill('7-2-40');
  await page.getByLabel('Landmark').fill('Opposite the bus stand');
  await page.getByLabel('PIN code').fill('509001');
  await page.getByTestId('address-save').click();

  await expect(page.getByTestId('cart-address')).toContainText('7-2-40');
  await page.getByRole('button', { name: 'Continue to checkout' }).click();
  await expect(page.getByTestId('checkout-payment')).toContainText('Cash on delivery');
  const place = page.getByTestId('checkout-place');
  await expect(place).toBeEnabled();
  const total = /₹[\d,.]+/.exec(await place.innerText())?.[0];
  expect(total, 'the Place order button shows the total').toBeTruthy();
  await place.click();

  await expect(page.getByTestId('order-tracking-screen')).toBeVisible();
  await expectStatus(page, 'Placed');
  await expect(page.getByTestId('order-bill')).toContainText(total!);
  const code = /RV-[0-9A-Z]{6}/.exec(await page.getByTestId('order-headline').innerText())?.[0];
  expect(code, 'the order page shows the order code').toBeTruthy();
  return { code: code!, total: total! };
}

/** The status on the customer's open order page, without a reload: the page keeps itself fresh. */
export const expectStatus = (page: Page, status: string) =>
  expect(page.getByTestId('order-status')).toHaveText(status, POLL);

// --- restaurant -------------------------------------------------------------

/**
 * Signs the owner in and sets the outlet to open round the clock on the Hours screen, so the
 * tests do not depend on the time they run at. Two windows a day leave no closed minute.
 */
export async function openOwner(context: BrowserContext): Promise<Page> {
  const page = await context.newPage();
  await signInWithPhone(page, 'restaurant', OUTLET.ownerPhone);
  await page.goto(`${urlOf('restaurant')}/hours`);
  const monday = page.getByRole('listitem').filter({ hasText: 'Open on Monday' });
  await expect(monday).toBeVisible();
  if ((await monday.getByRole('group').count()) === 1) {
    await monday.getByRole('button', { name: 'Add another time' }).click();
  }
  const windows = monday.getByRole('group');
  await expect(windows).toHaveCount(2);
  await windows.nth(0).getByLabel('Opens at').fill('00:00');
  await windows.nth(0).getByLabel('Closes at').fill('12:00');
  await windows.nth(1).getByLabel('Opens at').fill('12:00');
  await windows.nth(1).getByLabel('Closes at').fill('00:00');
  await page.getByRole('button', { name: 'Copy Monday to all days' }).click();
  await page.getByRole('button', { name: 'Save hours' }).click();
  await expect(page.getByText('Hours saved', { exact: true }).first()).toBeVisible();
  await page.goto(`${urlOf('restaurant')}/inbox`);
  await expect(page.getByTestId('inbox-screen')).toBeVisible();
  return page;
}

/** The card of one order in the given inbox tab. */
export async function inboxOrder(owner: Page, view: 'NEW' | 'PREPARING' | 'READY', code: string) {
  await owner.getByTestId(`inbox-tab-${view}`).click();
  const card = owner.getByTestId(`inbox-order-${code}`);
  await expect(card).toBeVisible(POLL);
  return card;
}

export async function acceptOrder(owner: Page, code: string) {
  const card = await inboxOrder(owner, 'NEW', code);
  await card.getByTestId('inbox-accept').click();
  await expect(card).toBeHidden(POLL);
}

// --- rider ------------------------------------------------------------------

export async function openRider(context: BrowserContext): Promise<Page> {
  const page = await context.newPage();
  await signInWithPhone(page, 'rider', RIDER.phone);
  await expect(page.getByTestId('home-screen')).toBeVisible();
  return page;
}

export async function goOnline(rider: Page) {
  await rider.goto(urlOf('rider'));
  await rider.getByRole('button', { name: 'Go online' }).click();
  await expect(rider.getByRole('button', { name: 'Go offline' })).toBeVisible();
}

// --- admin ------------------------------------------------------------------

/** Email + password, then the authenticator code. */
export async function openAdmin(context: BrowserContext): Promise<Page> {
  const page = await context.newPage();
  const account = loadAdmin();
  await page.goto(`${urlOf('admin')}/login`);
  await page.getByLabel('Work email').fill(account.email);
  await page.getByLabel('Password').fill(account.password);
  await page.getByTestId('login-submit-credentials').click();
  await expect(page.getByTestId('login-totp-form')).toBeVisible();
  const { code, step } = await freshTotp(account.totpSecret, account.usedStep);
  saveAdmin({ ...account, usedStep: step });
  await page.getByLabel('Authenticator code').fill(code);
  await expect(page.getByTestId('admin-shell')).toBeVisible();
  return page;
}

export interface CashDay {
  delivered: number;
  collectedPaise: number;
}

/** Reads the outlet's and the rider's rows of today's cash report (zero when not listed yet). */
export async function readCashReport(admin: Page): Promise<{ outlet: number; rider: CashDay }> {
  await admin.goto(`${urlOf('admin')}/reports`);
  const report = admin.getByTestId('reports-screen');
  await expect(report.getByRole('heading', { name: 'Delivery partners' })).toBeVisible();
  const cells = async (section: string, name: string) => {
    const row = report
      .getByRole('region', { name: section })
      .getByRole('row')
      .filter({ has: admin.getByRole('rowheader', { name }) });
    return (await row.count()) ? row.getByRole('cell').allInnerTexts() : null;
  };
  const outlet = await cells('Restaurants', OUTLET.name);
  const rider = await cells('Delivery partners', RIDER.name);
  return {
    outlet: Number(outlet?.[0] ?? 0),
    rider: { delivered: Number(rider?.[0] ?? 0), collectedPaise: paise(rider?.[1] ?? '₹0') },
  };
}

export const paise = (money: string) => Math.round(Number(money.replace(/[^\d.]/g, '')) * 100);
