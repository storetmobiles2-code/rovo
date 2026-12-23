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
import type { PartnerOrder } from '@rovo/api-client';
import { partnerRestaurant, problem, renderAt } from '../test/render';

const server = setupMsw();
let state: FakeAuthState;
let views: Record<string, PartnerOrder[]>;
let calls: { action: string; key: string | null; ifMatch: string | null; body: unknown }[];
let acks: string[];
let respondAccept: () => Response;

const inr = (amountPaise: number) => ({ amountPaise, currency: 'INR' as const });
const RID = 'rst_1';
const ITEM = '0193a000-0000-7000-8000-0000000000c1';

function partnerOrder(over: Partial<PartnerOrder> = {}): PartnerOrder {
  return {
    id: 'ord_1',
    code: 'RV-7Q2K9',
    status: 'PLACED',
    customerFirstName: 'Asha',
    customerNote: 'Less spicy',
    placedAt: '2026-12-15T08:00:00Z',
    acceptBy: new Date(Date.now() + 150_000).toISOString(),
    readyBy: null,
    prepTimeMinutes: null,
    paymentMethod: 'COD',
    total: inr(11400),
    earnings: { foodValue: inr(8000), commission: inr(1200), net: inr(6800) },
    version: 1,
    items: [
      {
        lineNo: 1,
        menuItemId: ITEM,
        variantId: null,
        name: 'Idli (2 pcs)',
        vegType: 'VEG',
        quantity: 2,
        unitPrice: inr(4000),
        lineTotal: inr(8000),
        available: true,
        addons: [{ addonId: 'a1', name: 'Coconut chutney', price: inr(0) }],
      },
    ],
    ...over,
  };
}

beforeEach(() => {
  views = { NEW: [partnerOrder()], PREPARING: [], READY: [], HISTORY: [] };
  calls = [];
  acks = [];
  respondAccept = () =>
    HttpResponse.json(partnerOrder({ status: 'ACCEPTED', version: 2, acceptBy: null }));
  state = createAuthState({ loginAs: fixtures.restaurantOwner() });
  state.session = fixtures.restaurantOwner();
  const record =
    (action: string) =>
    async ({ request }: { request: Request }) => {
      calls.push({
        action,
        key: request.headers.get('Idempotency-Key'),
        ifMatch: request.headers.get('If-Match'),
        body: request.headers.get('Content-Type')?.includes('json') ? await request.json() : null,
      });
    };
  server.use(
    ...authHandlers(state),
    http.get(`${API}/partner/restaurants`, () =>
      HttpResponse.json([
        partnerRestaurant({ id: RID, status: 'ACTIVE', acceptingOrders: true, avgPrepTimeMin: 20 }),
      ]),
    ),
    http.get(`${API}/partner/restaurants/:rid/orders`, ({ request }) => {
      const view = new URL(request.url).searchParams.get('view') ?? 'NEW';
      return HttpResponse.json({ items: views[view] ?? [], nextCursor: null });
    }),
    http.post(`${API}/partner/restaurants/:rid/orders/:oid/ack`, ({ params }) => {
      acks.push(String(params.oid));
      return new HttpResponse(null, { status: 204 });
    }),
    http.post(`${API}/partner/restaurants/:rid/orders/:oid/accept`, async (info) => {
      await record('accept')(info);
      const res = respondAccept();
      if (res.ok) {
        views.NEW = [];
        views.PREPARING = [
          partnerOrder({
            status: 'ACCEPTED',
            version: 2,
            acceptBy: null,
            readyBy: '2026-12-15T08:21:00Z',
          }),
        ];
      }
      return res;
    }),
    http.post(`${API}/partner/restaurants/:rid/orders/:oid/reject`, async (info) => {
      await record('reject')(info);
      views.NEW = [];
      return HttpResponse.json(partnerOrder({ status: 'REJECTED', acceptBy: null }));
    }),
    http.post(`${API}/partner/restaurants/:rid/orders/:oid/ready`, async (info) => {
      await record('ready')(info);
      views.PREPARING = [];
      return HttpResponse.json(partnerOrder({ status: 'READY_FOR_PICKUP', acceptBy: null }));
    }),
  );
});

describe('order inbox', () => {
  it('shows a new order, acknowledges it and accepts it with a prep time', async () => {
    renderAt('/inbox');
    const card = await screen.findByTestId('inbox-order-RV-7Q2K9');
    expect(card).toHaveTextContent('For Asha');
    expect(card).toHaveTextContent('2 × Idli (2 pcs)');
    expect(card).toHaveTextContent('Coconut chutney');
    expect(card).toHaveTextContent('Customer note: Less spicy');
    expect(card).toHaveTextContent('Collect cash');
    expect(card).toHaveTextContent('You get ₹68');
    expect(screen.getByTestId('inbox-tab-NEW')).toHaveTextContent('New (1)');
    await waitFor(() => expect(acks).toEqual(['ord_1']));
    await expectNoAxeViolations();

    await userEvent.click(within(card).getByLabelText('30 min'));
    await userEvent.click(within(card).getByTestId('inbox-accept'));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]).toMatchObject({
      action: 'accept',
      ifMatch: '"v1"',
      body: { prepTimeMinutes: 30 },
    });
    expect(calls[0]!.key).toBeTruthy();
    expect(await screen.findByText('No new orders')).toBeInTheDocument();

    await userEvent.click(screen.getByTestId('inbox-tab-PREPARING'));
    const preparing = await screen.findByTestId('inbox-order-RV-7Q2K9');
    expect(within(preparing).getByTestId('inbox-ready-by')).toHaveTextContent(/1:51/);
    await userEvent.click(within(preparing).getByTestId('inbox-ready'));
    await waitFor(() => expect(calls.map((c) => c.action)).toEqual(['accept', 'ready']));
    expect(await screen.findByText('Nothing being prepared')).toBeInTheDocument();
  });

  it('rejects for items out of stock and names the items', async () => {
    renderAt('/inbox');
    const card = await screen.findByTestId('inbox-order-RV-7Q2K9');
    await userEvent.click(within(card).getByTestId('inbox-reject-open'));
    const dialog = await screen.findByRole('dialog');
    const confirm = within(dialog).getByTestId('inbox-reject-confirm');
    await userEvent.click(within(dialog).getByLabelText('Items out of stock'));
    expect(confirm).toBeDisabled();
    await userEvent.click(within(dialog).getByLabelText('Idli (2 pcs)'));
    await userEvent.click(confirm);
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]).toMatchObject({
      action: 'reject',
      body: { reasonCode: 'ITEMS_OUT_OF_STOCK', outOfStockItemIds: [ITEM] },
    });
    expect(await screen.findByText('No new orders')).toBeInTheDocument();
  });

  it('pauses new orders when too busy', async () => {
    renderAt('/inbox');
    const card = await screen.findByTestId('inbox-order-RV-7Q2K9');
    await userEvent.click(within(card).getByTestId('inbox-reject-open'));
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByLabelText('Too busy right now'));
    await userEvent.click(within(dialog).getByLabelText('30 min'));
    await userEvent.click(within(dialog).getByTestId('inbox-reject-confirm'));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]!.body).toEqual({ reasonCode: 'TOO_BUSY', pauseMinutes: 30 });
  });

  it('explains when the time to accept has passed', async () => {
    respondAccept = () => problem(409, 'ACCEPT_WINDOW_CLOSED');
    renderAt('/inbox');
    const card = await screen.findByTestId('inbox-order-RV-7Q2K9');
    await userEvent.click(within(card).getByTestId('inbox-accept'));
    expect(await within(card).findByRole('alert')).toHaveTextContent(
      'The time to accept this order has passed.',
    );
  });

  it('says an order was cancelled while the screen is open, until it is tapped away', async () => {
    const old = partnerOrder({
      id: 'ord_0',
      code: 'RV-OLD00',
      status: 'CANCELLED',
      cancelReasonCode: 'CUSTOMER_OTHER',
      acceptBy: null,
    });
    views.HISTORY = [old];
    respondAccept = () => {
      views.HISTORY = [
        partnerOrder({
          id: 'ord_2',
          code: 'RV-GONE2',
          status: 'CANCELLED',
          cancelReasonCode: 'NO_RIDER_AVAILABLE',
          acceptBy: null,
          earnings: { foodValue: inr(8000), commission: inr(0), net: inr(8000) },
        }),
        partnerOrder({
          id: 'ord_3',
          code: 'RV-DOOR3',
          status: 'UNDELIVERABLE',
          cancelReasonCode: 'CUSTOMER_REFUSED',
          acceptBy: null,
          earnings: { foodValue: inr(8000), commission: inr(0), net: inr(0) },
        }),
        old,
      ];
      return HttpResponse.json(partnerOrder({ status: 'ACCEPTED', version: 2, acceptBy: null }));
    };
    renderAt('/inbox');
    const card = await screen.findByTestId('inbox-order-RV-7Q2K9');
    await userEvent.click(within(card).getByTestId('inbox-accept'));
    const notice = await screen.findByTestId('inbox-cancelled-RV-GONE2');
    expect(notice).toHaveTextContent('Order RV-GONE2 was cancelled.');
    expect(screen.queryByTestId('inbox-cancelled-RV-OLD00')).not.toBeInTheDocument();
    await expectNoAxeViolations();
    await userEvent.click(within(notice).getByRole('button', { name: 'OK, got it' }));
    expect(screen.queryByTestId('inbox-cancelled-RV-GONE2')).not.toBeInTheDocument();

    await userEvent.click(screen.getByTestId('inbox-tab-HISTORY'));
    const gone = await screen.findByTestId('inbox-order-RV-GONE2');
    expect(within(gone).getByTestId('inbox-closed')).toHaveTextContent(
      'This order was cancelled. No rider was free. You are still paid ₹80 for it.',
    );
    expect(gone).not.toHaveTextContent('You get');
    expect(
      within(screen.getByTestId('inbox-order-RV-DOOR3')).getByTestId('inbox-closed'),
    ).toHaveTextContent(/couldn't hand this order to the customer.*There is no payment/);
    expect(
      within(screen.getByTestId('inbox-order-RV-OLD00')).getByTestId('inbox-closed'),
    ).toHaveTextContent('The customer cancelled it.');
    await expectNoAxeViolations();
  });
});
