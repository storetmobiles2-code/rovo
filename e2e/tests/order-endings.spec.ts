import { acceptOrder, expectStatus, inboxOrder, placeOrder } from '../lib/actors';
import { expect, test } from '../lib/fixtures';

test('the customer cancels free of charge just after the restaurant accepts', async ({
  customer,
  owner,
}) => {
  const { code } = await placeOrder(customer);
  await acceptOrder(owner, code);

  // The free window is 60 s from placing the order. Reload rather than wait for the next poll.
  await customer.reload();
  await expectStatus(customer, 'Accepted');
  const card = customer.getByTestId('order-cancel');
  await expect(card).toContainText(/until/i);
  await card.getByTestId('order-cancel-open').click();
  const dialog = customer.getByRole('dialog');
  await expect(dialog.getByTestId('order-cancel-confirm')).toBeDisabled();
  await dialog.getByRole('radio', { name: 'I changed my mind' }).click();
  await dialog.getByTestId('order-cancel-confirm').click();
  await expectStatus(customer, 'Cancelled');
  await expect(customer.getByTestId('order-cancel')).toBeHidden();

  // The kitchen no longer sees it as work to do.
  await owner.reload();
  await owner.getByTestId('inbox-tab-PREPARING').click();
  await expect(owner.getByText('Nothing being prepared').or(owner.getByTestId('inbox-list-PREPARING'))).toBeVisible();
  await expect(owner.getByTestId(`inbox-order-${code}`)).toBeHidden();
});

test('the restaurant rejects an order and the customer is told', async ({ customer, owner }) => {
  const { code } = await placeOrder(customer);
  const card = await inboxOrder(owner, 'NEW', code);
  await card.getByTestId('inbox-reject-open').click();
  const dialog = owner.getByRole('dialog');
  await expect(dialog.getByTestId('inbox-reject-confirm')).toBeDisabled();
  await dialog.getByRole('radio', { name: 'Kitchen problem' }).click();
  await dialog.getByTestId('inbox-reject-confirm').click();
  await expect(card).toBeHidden();

  await expectStatus(customer, 'Declined');
  await expect(customer.getByTestId('order-headline')).toContainText("You don't need to pay anything");
  await expect(customer.getByTestId('order-cancel')).toBeHidden();
});
