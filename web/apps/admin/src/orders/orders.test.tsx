import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router';
import { beforeEach, describe, expect, it } from 'vitest';
import {
  type AdminOrder,
  type AdminOrderRow,
  createApiClient,
  type DailyCashReport,
} from '@rovo/api-client';
import { ApiClientProvider } from '@rovo/api-client/react';
import { SessionProvider } from '@rovo/auth';
import {
  cleanup,
  expectNoAxeViolations,
  fireEvent,
  render,
  screen,
  userEvent,
  waitFor,
  within,
} from '@rovo/testing';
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
import { reportCsv, todayInIndia } from '../reports/csv';
import { createAdminRouter } from '../router';

const problem = (status: number, code: string) =>
  HttpResponse.json(
    { type: `/problems/${code.toLowerCase()}`, title: code, status, code },
    { status, headers: { 'Content-Type': 'application/problem+json' } },
  );

const inr = (amountPaise: number) => ({ amountPaise, currency: 'INR' as const });

function row(over: Partial<AdminOrderRow> = {}): AdminOrderRow {
  return {
    id: 'ord_1',
    code: 'RV-4K7M2P',
    cityId: 'city_mbnr',
    status: 'PREPARING',
    paymentMethod: 'COD',
    total: inr(38_100),
    restaurantId: 'rst_1',
    restaurantName: 'Sri Sai Tiffins',
    customerFirstName: 'Asha',
    placedAt: new Date(Date.now() - 6 * 60_000).toISOString(),
    deliveredAt: null,
    closedAt: null,
    deliveryStatus: 'ASSIGNED',
    riderName: 'Ravi',
    ...over,
  };
}

function order(over: Partial<AdminOrder> = {}): AdminOrder {
  return {
    ...row({
      status: 'DELIVERED',
      deliveryStatus: 'DELIVERED',
      deliveredAt: '2026-12-19T08:40:00Z',
    }),
    cancelReasonCode: null,
    cancelledByRole: null,
    cancelNote: null,
    faultParty: null,
    restaurantOwed: null,
    customerId: 'usr_1',
    customerCodOff: false,
    deliveryId: 'dlv_1',
    undeliverableRequest: null,
    customerNote: 'Less spicy please',
    items: [
      { name: 'Chicken Dum Biryani', variantName: null, quantity: 1, lineTotal: inr(30_000) },
    ],
    amounts: {
      itemTotal: inr(30_000),
      packaging: inr(1_500),
      deliveryFee: inr(3_000),
      platformFee: inr(500),
      discount: inr(0),
      tax: inr(3_100),
      total: inr(38_100),
    },
    history: [
      {
        fromStatus: null,
        toStatus: 'PLACED',
        actorType: 'CUSTOMER',
        reasonCode: null,
        note: null,
        at: '2026-12-19T08:00:00Z',
      },
      {
        fromStatus: 'PLACED',
        toStatus: 'ACCEPTED',
        actorType: 'RESTAURANT',
        reasonCode: null,
        note: null,
        at: '2026-12-19T08:01:00Z',
      },
      {
        fromStatus: 'PICKED_UP',
        toStatus: 'DELIVERED',
        actorType: 'RIDER',
        reasonCode: null,
        note: null,
        at: '2026-12-19T08:40:00Z',
      },
    ],
    messages: [
      {
        recipientType: 'RESTAURANT',
        template: 'rovo_new_order',
        status: 'SENT',
        lastError: null,
        createdAt: '2026-12-19T08:00:01Z',
        sentAt: '2026-12-19T08:00:02Z',
      },
      {
        recipientType: 'CUSTOMER',
        template: 'rovo_order_delivered',
        status: 'FAILED',
        lastError: 'Template is paused',
        createdAt: '2026-12-19T08:40:01Z',
        sentAt: null,
      },
    ],
    ...over,
  };
}

function report(): DailyCashReport {
  return {
    cityId: 'city_mbnr',
    date: todayInIndia(),
    timezone: 'Asia/Kolkata',
    generatedAt: new Date().toISOString(),
    orders: { placed: 5, delivered: 3, cancelled: 1, deliveredValue: inr(114_300) },
    riders: [
      {
        riderId: 'rdr_1',
        name: 'Ravi',
        deliveries: 2,
        codCollected: inr(76_200),
        handedIn: inr(50_000),
        cashInHand: inr(26_200),
      },
      {
        riderId: 'rdr_2',
        name: '=Saleem',
        deliveries: 1,
        codCollected: inr(38_100),
        handedIn: inr(0),
        cashInHand: inr(38_100),
      },
    ],
    restaurants: [
      {
        restaurantId: 'rst_1',
        name: 'Sri Sai Tiffins',
        delivered: 3,
        foodValue: inr(94_500),
        commission: inr(14_175),
        compensated: 1,
        compensation: inr(30_000),
        owed: inr(110_325),
      },
    ],
    totals: {
      codCollected: inr(114_300),
      handedIn: inr(50_000),
      owedToRestaurants: inr(110_325),
      commission: inr(14_175),
      compensation: inr(30_000),
    },
  };
}

const AFTER: Record<string, AdminOrder['status']> = {
  cancel: 'CANCELLED',
  'accept-on-behalf': 'ACCEPTED',
};

let auth: FakeAuthState;
let queries: string[];
let current: AdminOrder;
let bodies: Record<string, unknown>;
let steppedUp: boolean;
const server = setupMsw();

beforeEach(() => {
  auth = createAuthState({ session: fixtures.admin() });
  queries = [];
  current = order();
  bodies = {};
  steppedUp = true;
  server.use(
    ...authHandlers(auth),
    http.get(`${API}/admin/orders`, ({ request }) => {
      const qs = new URL(request.url).searchParams;
      queries.push(qs.toString());
      const view = qs.get('view');
      if (view === 'ISSUES')
        return HttpResponse.json({
          items: [
            row({
              id: 'ord_2',
              code: 'RV-9Q2W3E',
              status: 'CANCELLED',
              riderName: null,
              deliveryStatus: null,
            }),
          ],
        });
      if (qs.get('q') === 'NOPE') return HttpResponse.json({ items: [] });
      return HttpResponse.json({ items: [row()] });
    }),
    http.get(`${API}/admin/orders/:id`, () => HttpResponse.json(current)),
    http.post(`${API}/admin/orders/:id/:action`, async ({ request, params }) => {
      if (!steppedUp) return problem(401, 'STEP_UP_REQUIRED');
      const action = String(params.action);
      bodies[action] = await request.json();
      current = { ...current, status: AFTER[action] ?? 'READY_FOR_PICKUP' };
      return HttpResponse.json({
        id: current.id,
        code: current.code,
        status: current.status,
        version: 2,
        cancelReasonCode: null,
        faultParty: null,
        restaurantOwed: null,
      });
    }),
    http.post(`${API}/auth/admin/step-up`, () => {
      steppedUp = true;
      return HttpResponse.json({ stepUpExpiresAt: new Date(Date.now() + 300_000).toISOString() });
    }),
    http.post(`${API}/admin/users/:id/cod-status`, async ({ request, params }) => {
      bodies.cod = { id: params.id, ...((await request.json()) as object) };
      current = { ...current, customerCodOff: false };
      return HttpResponse.json({ userId: 'usr_1', status: 'ENABLED', strikes: 0 });
    }),
    http.get(`${API}/public/cities`, () =>
      HttpResponse.json([
        {
          id: 'city_mbnr',
          code: 'MBNR',
          name: 'Mahabubnagar',
          status: 'LIVE',
          centroid: { lat: 16.73, lng: 77.98 },
        },
      ]),
    ),
    http.get(`${API}/admin/reports/daily-cash`, ({ request }) => {
      queries.push(new URL(request.url).searchParams.toString());
      return HttpResponse.json(report());
    }),
  );
});

function renderAt(path: string) {
  const router = createAdminRouter(createMemoryHistory({ initialEntries: [path] }));
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={queryClient}>
      <ApiClientProvider client={createApiClient({ app: 'admin', version: '0.0.0-test' })}>
        <SessionProvider>
          <RouterProvider router={router} />
        </SessionProvider>
      </ApiClientProvider>
    </QueryClientProvider>,
  );
  return router;
}

describe('order board', () => {
  it('lists live orders, switches views and searches by code', async () => {
    const user = userEvent.setup();
    renderAt('/orders');
    const link = await screen.findByRole('link', { name: 'RV-4K7M2P' });
    expect(link).toHaveAttribute('href', '/orders/ord_1');
    const line = link.closest('tr')!;
    expect(within(line).getByText('Preparing')).toBeInTheDocument();
    expect(within(line).getByText('Ravi')).toBeInTheDocument();
    expect(within(line).getByText(/₹381 · cash/)).toBeInTheDocument();
    await expectNoAxeViolations();

    await user.click(screen.getByRole('button', { name: 'Cancelled today' }));
    expect(await screen.findByRole('link', { name: 'RV-9Q2W3E' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Cancelled today' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await user.click(screen.getByRole('button', { name: 'Live' }));
    await user.type(screen.getByLabelText('Order code'), 'NOPE');
    await user.click(screen.getByRole('button', { name: 'Search' }));
    expect(await screen.findByText('No live orders right now.')).toBeInTheDocument();
    expect(queries).toContain('view=LIVE&q=NOPE');
  });

  it('shows one order with its bill, history and WhatsApp messages', async () => {
    renderAt('/orders/ord_1');
    expect(await screen.findByRole('heading', { name: 'RV-4K7M2P', level: 1 })).toBeInTheDocument();
    expect(screen.getByText('1 × Chicken Dum Biryani')).toBeInTheDocument();
    expect(screen.getByText('Less spicy please')).toBeInTheDocument();
    const messages = screen.getByRole('region', { name: 'WhatsApp messages' });
    expect(within(messages).getByText('New order')).toBeInTheDocument();
    expect(within(messages).getByText('Not sent')).toBeInTheDocument();
    expect(within(messages).getByText('Template is paused')).toBeInTheDocument();
    const history = screen.getByRole('region', { name: 'What happened' });
    expect(within(history).getByText(/delivery partner/)).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('lets finance read orders too', async () => {
    auth.session = {
      ...fixtures.admin(),
      roles: [{ role: 'ADMIN_FINANCE', cityId: 'city_mbnr', restaurantId: null }],
    };
    renderAt('/orders');
    expect(await screen.findByRole('link', { name: 'RV-4K7M2P' })).toBeInTheDocument();
  });
});

function as(role: 'ADMIN_SUPPORT' | 'ADMIN_FINANCE' | 'ADMIN_OPS') {
  auth.session = {
    ...fixtures.admin(),
    roles: [{ role, cityId: 'city_mbnr', restaurantId: null }],
  };
}

describe('stepping in on an order', () => {
  it('cancels with a reason, saying what the restaurant is paid (axe)', async () => {
    const user = userEvent.setup();
    current = order({ status: 'PREPARING', deliveryStatus: 'ASSIGNED', deliveredAt: null });
    as('ADMIN_SUPPORT');
    renderAt('/orders/ord_1');
    await user.click(await screen.findByRole('button', { name: 'Cancel order' }));
    expect(screen.queryByRole('button', { name: /for the restaurant/ })).not.toBeInTheDocument();
    const dialog = await screen.findByRole('dialog', { name: 'Cancel order RV-4K7M2P' });
    const submit = within(dialog).getByRole('button', { name: 'Cancel order' });
    await user.click(submit);
    expect(within(dialog).getByText('This field is required.')).toBeInTheDocument();

    const reason = within(dialog).getByRole('combobox', { name: /Reason/ });
    await user.selectOptions(reason, 'RESTAURANT_CANNOT_FULFIL');
    expect(within(dialog).getByLabelText('Whose fault is it?')).toHaveValue('RESTAURANT');
    expect(within(dialog).getByText(/paid nothing/)).toBeInTheDocument();
    await user.selectOptions(reason, 'CUSTOMER_REQUEST_AFTER_GRACE');
    expect(within(dialog).getByText(/paid for it, without commission/)).toHaveTextContent(
      /counts against the customer/,
    );
    await expectNoAxeViolations();
    await user.click(submit);
    expect(within(dialog).getByText('This field is required.')).toBeInTheDocument();
    expect(bodies.cancel).toBeUndefined();
    await user.type(within(dialog).getByLabelText('Note'), 'Asked by phone');
    await user.click(submit);
    await waitFor(() =>
      expect(bodies.cancel).toEqual({
        reasonCode: 'CUSTOMER_REQUEST_AFTER_GRACE',
        faultParty: 'CUSTOMER',
        refundPolicy: 'NONE',
        note: 'Asked by phone',
      }),
    );
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Cancel order' })).not.toBeInTheDocument(),
    );
  });

  it('leaves an order that is out for delivery to ops, with a fresh code', async () => {
    const user = userEvent.setup();
    current = order({ status: 'PICKED_UP', deliveryStatus: 'PICKED_UP', deliveredAt: null });
    steppedUp = false;
    as('ADMIN_OPS');
    renderAt('/orders/ord_1');
    await user.click(await screen.findByRole('button', { name: 'Cancel order' }));
    const dialog = await screen.findByRole('dialog', { name: 'Cancel order RV-4K7M2P' });
    await user.selectOptions(
      within(dialog).getByRole('combobox', { name: /Reason/ }),
      'RIDER_ACCIDENT',
    );
    await user.type(within(dialog).getByLabelText('Note'), 'Bike slipped');
    await user.click(within(dialog).getByRole('button', { name: 'Cancel order' }));
    const form = await screen.findByTestId('step-up-form');
    expect(bodies.cancel).toBeUndefined();
    await user.type(within(form).getByLabelText('Authenticator code'), '654321');
    await user.click(within(form).getByRole('button', { name: 'Confirm' }));
    await waitFor(() => expect(bodies.cancel).toMatchObject({ faultParty: 'RIDER' }));
  });

  it('hides what a role may not do', async () => {
    current = order({ status: 'PICKED_UP', deliveryStatus: 'PICKED_UP', deliveredAt: null });
    as('ADMIN_SUPPORT');
    renderAt('/orders/ord_1');
    expect(await screen.findByRole('region', { name: 'Bill' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Cancel order' })).not.toBeInTheDocument();
    cleanup();
    current = order({ status: 'PLACED', deliveryStatus: null, deliveredAt: null });
    as('ADMIN_FINANCE');
    renderAt('/orders/ord_1');
    expect(await screen.findByRole('region', { name: 'Bill' })).toBeInTheDocument();
    expect(screen.queryByRole('group', { name: 'Step in' })).not.toBeInTheDocument();
  });

  it('accepts and marks ready for a restaurant that agreed by phone', async () => {
    const user = userEvent.setup();
    current = order({ status: 'PLACED', deliveryStatus: null, deliveredAt: null });
    renderAt('/orders/ord_1');
    await user.click(await screen.findByRole('button', { name: 'Accept for the restaurant' }));
    let dialog = await screen.findByRole('dialog');
    const prep = within(dialog).getByLabelText('Minutes to prepare');
    await user.clear(prep);
    await user.type(prep, '3');
    await user.click(within(dialog).getByRole('button', { name: 'Accept for the restaurant' }));
    expect(within(dialog).getByText('Enter 5 to 90 minutes.')).toBeInTheDocument();
    await user.clear(prep);
    await user.type(prep, '25');
    await user.type(within(dialog).getByLabelText('Reason'), 'Owner agreed by phone');
    await expectNoAxeViolations();
    await user.click(within(dialog).getByRole('button', { name: 'Accept for the restaurant' }));
    await waitFor(() =>
      expect(bodies['accept-on-behalf']).toEqual({
        prepTimeMinutes: 25,
        reason: 'Owner agreed by phone',
      }),
    );

    await user.click(await screen.findByRole('button', { name: 'Mark ready for the restaurant' }));
    dialog = await screen.findByRole('dialog', { name: 'Mark order RV-4K7M2P ready' });
    await user.type(within(dialog).getByLabelText('Reason'), 'Food is packed');
    await user.click(within(dialog).getByRole('button', { name: 'Mark ready for the restaurant' }));
    await waitFor(() => expect(bodies['ready-on-behalf']).toEqual({ reason: 'Food is packed' }));
  });

  it('shows how a failed order was settled and lets cash be allowed again (axe)', async () => {
    const user = userEvent.setup();
    current = order({
      status: 'UNDELIVERABLE',
      deliveryStatus: 'FAILED',
      deliveredAt: null,
      cancelReasonCode: 'CUSTOMER_REFUSED',
      cancelledByRole: 'ADMIN',
      cancelNote: 'Refused at the door',
      faultParty: 'CUSTOMER',
      restaurantOwed: inr(26_775),
      customerCodOff: true,
    });
    renderAt('/orders/ord_1');
    expect(await screen.findByText('Customer refused the order')).toBeInTheDocument();
    expect(screen.getByText('₹267.75')).toBeInTheDocument();
    expect(screen.getByText('Refused at the door')).toBeInTheDocument();
    await expectNoAxeViolations();
    await user.click(screen.getByRole('button', { name: 'Allow cash again' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText('Reason'), 'Spoke to the customer');
    await user.click(within(dialog).getByRole('button', { name: 'Allow cash again' }));
    await waitFor(() =>
      expect(bodies.cod).toEqual({
        id: 'usr_1',
        status: 'ENABLED',
        reason: 'Spoke to the customer',
      }),
    );
  });

  it("puts a partner's open request in front of support", async () => {
    current = order({
      status: 'PICKED_UP',
      deliveryStatus: 'AT_DROP',
      deliveredAt: null,
      undeliverableRequest: {
        reasonCode: 'COD_PAYMENT_REFUSED',
        note: null,
        requestedAt: new Date().toISOString(),
        callAttempts: 1,
        atDropAt: null,
      },
    });
    as('ADMIN_SUPPORT');
    renderAt('/orders/ord_1');
    const card = await screen.findByRole('region', { name: "Can't deliver: decide now" });
    expect(within(card).getByText('Customer would not pay in cash')).toBeInTheDocument();
    expect(within(card).getByText(/1 call to the customer/)).toBeInTheDocument();
    expect(
      within(card).getByRole('button', { name: 'Close order RV-4K7M2P as undeliverable' }),
    ).toBeInTheDocument();
  });
});

describe('daily cash report', () => {
  it('shows today for the city, what riders hold and what restaurants are owed', async () => {
    renderAt('/reports');
    expect(
      await screen.findByRole('heading', { name: 'Daily cash report', level: 1 }),
    ).toBeInTheDocument();
    const restaurants = await screen.findByRole('region', { name: 'Restaurants' });
    expect(within(restaurants).getByText('Sri Sai Tiffins').closest('tr')).toHaveTextContent(
      '₹1,103.25',
    );
    expect(screen.getByText(/includes ₹300 for failed orders/)).toBeInTheDocument();
    const riders = screen.getByRole('region', { name: 'Delivery partners' });
    expect(within(riders).getByText('Ravi').closest('tr')).toHaveTextContent('₹262');
    expect(screen.getByText('5 placed, 1 cancelled')).toBeInTheDocument();
    expect(queries).toContain(`cityId=city_mbnr&date=${todayInIndia()}`);
    expect(screen.getByLabelText('Day')).toHaveValue(todayInIndia());
    await expectNoAxeViolations();
  });

  it('asks for another day', async () => {
    renderAt('/reports');
    const day = await screen.findByLabelText('Day');
    fireEvent.change(day, { target: { value: '2026-12-01' } });
    await waitFor(() => expect(queries).toContain('cityId=city_mbnr&date=2026-12-01'));
  });

  it('writes a CSV in rupees that a spreadsheet cannot run', () => {
    const csv = reportCsv(report(), (k) => k.split('.').pop()!);
    const lines = csv.trim().split('\r\n');
    expect(lines[1]).toBe('"Sri Sai Tiffins","3","945.00","141.75","1","300.00","1103.25"');
    expect(lines.some((l) => l.startsWith(`"'=Saleem"`))).toBe(true);
  });
});
