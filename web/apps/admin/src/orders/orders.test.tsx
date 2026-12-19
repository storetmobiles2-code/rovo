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

function order(): AdminOrder {
  return {
    ...row({
      status: 'DELIVERED',
      deliveryStatus: 'DELIVERED',
      deliveredAt: '2026-12-19T08:40:00Z',
    }),
    cancelReasonCode: null,
    cancelledByRole: null,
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
        at: '2026-12-19T08:00:00Z',
      },
      {
        fromStatus: 'PLACED',
        toStatus: 'ACCEPTED',
        actorType: 'RESTAURANT',
        reasonCode: null,
        at: '2026-12-19T08:01:00Z',
      },
      {
        fromStatus: 'PICKED_UP',
        toStatus: 'DELIVERED',
        actorType: 'RIDER',
        reasonCode: null,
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
        owed: inr(80_325),
      },
    ],
    totals: {
      codCollected: inr(114_300),
      handedIn: inr(50_000),
      owedToRestaurants: inr(80_325),
      commission: inr(14_175),
    },
  };
}

let auth: FakeAuthState;
let queries: string[];
const server = setupMsw();

beforeEach(() => {
  auth = createAuthState({ session: fixtures.admin() });
  queries = [];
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
    http.get(`${API}/admin/orders/:id`, () => HttpResponse.json(order())),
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

describe('daily cash report', () => {
  it('shows today for the city, what riders hold and what restaurants are owed', async () => {
    renderAt('/reports');
    expect(
      await screen.findByRole('heading', { name: 'Daily cash report', level: 1 }),
    ).toBeInTheDocument();
    const restaurants = await screen.findByRole('region', { name: 'Restaurants' });
    expect(within(restaurants).getByText('Sri Sai Tiffins').closest('tr')).toHaveTextContent(
      '₹803.25',
    );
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
    expect(lines[1]).toBe('"Sri Sai Tiffins","3","945.00","141.75","803.25"');
    expect(lines.some((l) => l.startsWith(`"'=Saleem"`))).toBe(true);
  });
});
