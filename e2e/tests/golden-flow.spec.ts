import {
  acceptOrder,
  expectStatus,
  goOnline,
  inboxOrder,
  OUTLET,
  paise,
  placeOrder,
  readCashReport,
  RIDER,
} from '../lib/actors';
import { expect, test } from '../lib/fixtures';
import { urlOf } from '../lib/stack';

test('a cash order goes from the cart to the daily cash report', async ({
  customer,
  owner,
  rider,
  admin,
}) => {
  const before = await readCashReport(admin);

  const { code, total } = await test.step('the customer orders with cash on delivery', () =>
    placeOrder(customer));

  await test.step('the restaurant accepts and marks the food ready', async () => {
    await acceptOrder(owner, code);
    const card = await inboxOrder(owner, 'PREPARING', code);
    await card.getByTestId('inbox-ready').click();
    await inboxOrder(owner, 'READY', code);
    await expectStatus(customer, 'Ready');
  });

  await test.step('the admin assigns an online rider', async () => {
    await goOnline(rider);
    await admin.goto(`${urlOf('admin')}/dispatch`);
    const row = admin.getByRole('row').filter({ hasText: code });
    await expect(row).toContainText(OUTLET.name);
    await expect(row).toContainText(total);
    await admin.getByRole('button', { name: `Assign order ${code}` }).click();
    const dialog = admin.getByRole('dialog');
    await dialog.getByRole('radio', { name: RIDER.name }).check();
    await dialog.getByLabel('Reason').fill('Nearest online partner');
    await dialog.getByRole('button', { name: 'Assign', exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(row).toContainText(RIDER.name);
  });

  await test.step('the rider picks up, delivers and collects the cash', async () => {
    await rider.getByRole('link', { name: 'Open delivery' }).click({ timeout: 60_000 });
    await expect(rider.getByTestId('delivery-screen')).toContainText(code);
    await rider.getByRole('button', { name: "I've reached the restaurant" }).click();
    await rider.getByRole('button', { name: "I've picked up the order" }).click();
    await expectStatus(customer, 'On the way');
    await rider.getByRole('button', { name: "I've reached the customer" }).click();
    const finish = rider.getByRole('button', { name: 'Mark delivered' });
    await expect(finish, 'the cash must be confirmed first').toBeDisabled();
    await rider.getByRole('checkbox', { name: `I collected ${total}` }).check();
    await finish.click();
    await expect(rider.getByText('Delivered. Well done!')).toBeVisible();
  });

  await test.step('the customer sees Delivered', () => expectStatus(customer, 'Delivered'));

  await test.step('the daily cash report shows the order', async () => {
    const after = await readCashReport(admin);
    expect(after.outlet - before.outlet).toBe(1);
    expect(after.rider.delivered - before.rider.delivered).toBe(1);
    expect(after.rider.collectedPaise - before.rider.collectedPaise).toBe(paise(total));
  });
});
