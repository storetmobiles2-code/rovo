import { beforeEach, describe, expect, it } from 'vitest';
import { expectNoAxeViolations, screen, userEvent, waitFor, within } from '@rovo/testing';
import {
  API,
  authHandlers,
  createAuthState,
  type FakeAuthState,
  fixtures,
  http,
  HttpResponse,
  setupMsw,
} from '@rovo/testing/msw';
import type { Order, OrderSummary } from '@rovo/api-client';
import { order, ORDER_ID, summary } from '../test/orders';
import { problem, renderAt, resetStores } from '../test/render';

const server = setupMsw();
let state: FakeAuthState;
let current: Order;
let cancels: { key: string | null; body: unknown }[];
let respondCancel: () => Response;
let lists: Record<string, OrderSummary[]>;

beforeEach(() => {
  resetStores();
  current = order();
  cancels = [];
  lists = { ACTIVE: [], PAST: [] };
  respondCancel = () => {
    current = order({
      status: 'CANCELLED',
      paymentStatus: 'UNPAID',
      cancelReasonCode: 'CUSTOMER_CHANGED_MIND',
      cancellable: { allowed: false },
      timeline: [...current.timeline, { at: '2026-12-15T08:01:00Z', status: 'CANCELLED' }],
    });
    return HttpResponse.json(current);
  };
  state = createAuthState({ loginAs: fixtures.customer() });
  state.session = fixtures.customer();
  server.use(
    ...authHandlers(state),
    http.get(`${API}/orders/:id`, () => HttpResponse.json(current)),
    http.post(`${API}/orders/:id/cancel`, async ({ request }) => {
      cancels.push({ key: request.headers.get('Idempotency-Key'), body: await request.json() });
      return respondCancel();
    }),
    http.get(`${API}/orders`, ({ request }) => {
      const status = new URL(request.url).searchParams.get('status') ?? 'ACTIVE';
      return HttpResponse.json({ items: lists[status] ?? [], nextCursor: null });
    }),
  );
});

describe('order tracking', () => {
  it('shows a placed cash-on-delivery order waiting for the restaurant', async () => {
    renderAt(`/orders/${ORDER_ID}`);
    const head = await screen.findByTestId('order-headline');
    expect(head).toHaveTextContent('Order RV-7Q2K9');
    expect(head).toHaveTextContent('Waiting for the restaurant');
    expect(screen.getByTestId('order-cod')).toHaveTextContent('Pay ₹114 in cash');
    expect(screen.getByTestId('order-bill')).toHaveTextContent('Idli (2 pcs) × 2');
    expect(screen.queryByTestId('order-eta')).not.toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('shows the arrival time and progress once the restaurant is cooking', async () => {
    current = order({
      status: 'PREPARING',
      cancellable: { allowed: false },
      timeline: [
        { at: '2026-12-15T08:00:00Z', status: 'PLACED' },
        { at: '2026-12-15T08:01:00Z', status: 'ACCEPTED' },
        { at: '2026-12-15T08:02:00Z', status: 'PREPARING' },
      ],
    });
    renderAt(`/orders/${ORDER_ID}`);
    expect(await screen.findByTestId('order-eta')).toHaveTextContent(/Arriving by 2:10/);
    expect(screen.getByText('Being prepared').closest('li')).toHaveAttribute(
      'aria-current',
      'step',
    );
    expect(screen.queryByTestId('order-cancel')).not.toBeInTheDocument();
  });

  it('cancels with a reason', async () => {
    renderAt(`/orders/${ORDER_ID}`);
    await userEvent.click(await screen.findByTestId('order-cancel-open'));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByTestId('order-cancel-confirm')).toBeDisabled();
    await userEvent.click(within(dialog).getByLabelText('I ordered by mistake'));
    await userEvent.click(within(dialog).getByTestId('order-cancel-confirm'));
    await waitFor(() => expect(screen.getByTestId('order-status')).toHaveTextContent('Cancelled'));
    expect(cancels).toHaveLength(1);
    expect(cancels[0]!.body).toEqual({ reasonCode: 'CUSTOMER_ORDERED_BY_MISTAKE' });
    expect(cancels[0]!.key).toBeTruthy();
    expect(screen.getByTestId('order-headline')).toHaveTextContent("don't need to pay");
    expect(screen.queryByTestId('order-cancel')).not.toBeInTheDocument();
  });

  it('explains when it is too late to cancel', async () => {
    respondCancel = () => problem(409, 'CANCEL_GRACE_EXPIRED');
    renderAt(`/orders/${ORDER_ID}`);
    await userEvent.click(await screen.findByTestId('order-cancel-open'));
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByLabelText('I changed my mind'));
    await userEvent.click(within(dialog).getByTestId('order-cancel-confirm'));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('too late to cancel');
  });

  it('tells the customer when the restaurant did not respond', async () => {
    current = order({
      status: 'CANCELLED',
      paymentStatus: 'UNPAID',
      cancelReasonCode: 'RESTAURANT_UNRESPONSIVE',
      cancellable: { allowed: false },
    });
    renderAt(`/orders/${ORDER_ID}`);
    expect(await screen.findByTestId('order-headline')).toHaveTextContent(
      "The restaurant didn't respond",
    );
    expect(screen.queryByTestId('order-cod')).not.toBeInTheDocument();
  });

  it.each([
    ['CANCELLED', 'NO_RIDER_AVAILABLE', 'No rider was free to deliver this order'],
    ['CANCELLED', 'ADMIN_OTHER', "This order was cancelled. You don't need to pay anything."],
    ['UNDELIVERABLE', 'CUSTOMER_UNREACHABLE', "The rider couldn't reach you at the address"],
    ['UNDELIVERABLE', 'RIDER_OTHER', "We couldn't deliver this order, so it is closed."],
  ] as const)('says why an order ended: %s, %s', async (status, cancelReasonCode, text) => {
    current = order({
      status,
      paymentStatus: 'COD_NOT_COLLECTED',
      cancelReasonCode,
      cancellable: { allowed: false },
    });
    renderAt(`/orders/${ORDER_ID}`);
    expect(await screen.findByTestId('order-headline')).toHaveTextContent(text);
    expect(screen.queryByTestId('order-cod')).not.toBeInTheDocument();
    expect(screen.queryByTestId('order-cancel')).not.toBeInTheDocument();
    await expectNoAxeViolations();
  });
});

describe('orders list', () => {
  it('lists orders on the way and past ones', async () => {
    lists.ACTIVE = [summary()];
    lists.PAST = [summary(order({ id: 'o2', code: 'RV-AAAA1', status: 'DELIVERED' }))];
    const router = renderAt('/orders');
    const active = await screen.findByTestId('orders-active-list');
    expect(active).toHaveTextContent('Sri Sai Tiffins');
    expect(active).toHaveTextContent('Placed');
    expect(screen.getByTestId('orders-past-list')).toHaveTextContent('Delivered');
    await expectNoAxeViolations();
    await userEvent.click(screen.getByTestId('order-row-RV-7Q2K9'));
    await waitFor(() => expect(router.state.location.pathname).toBe(`/orders/${ORDER_ID}`));
  });

  it('shows an empty state with no orders', async () => {
    renderAt('/orders');
    expect(await screen.findByText('No orders yet')).toBeInTheDocument();
  });
});
