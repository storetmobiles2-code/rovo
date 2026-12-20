import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { createApiClient, type RiderDelivery, type RiderProfile } from '@rovo/api-client';
import { ApiClientProvider } from '@rovo/api-client/react';
import { SessionProvider } from '@rovo/auth';
import { expectNoAxeViolations, render, screen, userEvent, waitFor } from '@rovo/testing';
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
import { createAppRouter } from './router';

const problem = (status: number, code: string, extra: Record<string, unknown> = {}) =>
  HttpResponse.json(
    { type: `/problems/${code.toLowerCase()}`, title: code, status, code, ...extra },
    { status, headers: { 'Content-Type': 'application/problem+json' } },
  );

const inr = (amountPaise: number) => ({ amountPaise, currency: 'INR' as const });

function profile(over: Partial<RiderProfile> = {}): RiderProfile {
  return {
    id: 'rdr_1',
    userId: 'usr_rider_1',
    cityId: 'city_mbnr',
    status: 'ACTIVE',
    statusReason: null,
    vehicleType: 'MOTORCYCLE',
    vehicleRegNo: 'TS07AB1234',
    emergencyContact: { name: 'Fatima', phone: '+919876500001' },
    legalName: 'Ramesh Kumar',
    dateOfBirth: '1998-04-02',
    gender: 'MALE',
    residentialState: 'Telangana',
    residentialDistrict: 'Mahabubnagar',
    portalWorkerIdLast4: null,
    cashLimit: inr(200_000),
    approvedAt: '2026-12-16T10:00:00Z',
    version: 3,
    createdAt: '2026-12-15T10:00:00Z',
    availability: {
      state: 'OFFLINE',
      onlineSince: null,
      lastLocation: null,
      lastLocationAt: null,
      activeDeliveryCount: 0,
      cashInHand: inr(0),
      codBlocked: false,
    },
    name: 'Ramesh',
    phone: '+919999900022',
    ...over,
  };
}

function delivery(over: Partial<RiderDelivery> = {}): RiderDelivery {
  return {
    id: 'dlv_1',
    orderId: 'ord_1',
    orderCode: 'RV-1042',
    status: 'ASSIGNED',
    version: 1,
    pickup: {
      restaurantName: 'Sri Sai Tiffins',
      address: 'Main Road, New Town',
      landmark: 'Near the clock tower',
      location: { lat: 16.7392, lng: 77.9935 },
      phone: '+919000000001',
      orderStatus: 'PREPARING',
      itemCount: 3,
    },
    drop: {
      customerFirstName: 'Lakshmi',
      houseNo: '4-12',
      buildingStreet: 'Padmavathi Colony',
      landmark: 'Opposite the temple',
      locality: 'Padmavathi Colony',
      pinCode: '509001',
      location: { lat: 16.75, lng: 78.0 },
      contactPhoneMasked: '+91 ••••• •3210',
      contactPhone: null,
      instructions: 'Ring twice',
    },
    cod: { required: true, amount: inr(38_100) },
    requiresDeliveryCode: false,
    distanceM: 2400,
    milestones: [],
    ...over,
  };
}

let state: FakeAuthState;
let me: RiderProfile | null;
const server = setupMsw();
const realGeo = Object.getOwnPropertyDescriptor(navigator, 'geolocation');

function stubGeo(fail?: number) {
  Object.defineProperty(navigator, 'geolocation', {
    configurable: true,
    value: {
      getCurrentPosition: (ok: PositionCallback, bad: PositionErrorCallback) =>
        fail
          ? bad({ code: fail, message: 'no' } as GeolocationPositionError)
          : ok({
              coords: { latitude: 16.74, longitude: 78.0, accuracy: 12 },
            } as GeolocationPosition),
    },
  });
}

beforeEach(() => {
  state = createAuthState({ loginAs: fixtures.rider() });
  state.session = { ...fixtures.rider(), preferredLocale: 'en' };
  me = profile();
  stubGeo();
  server.use(
    ...authHandlers(state),
    http.get(`${API}/rider/me`, () => (me ? HttpResponse.json(me) : problem(404, 'NOT_FOUND'))),
    http.get(`${API}/rider/deliveries/active`, () => HttpResponse.json(null)),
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
  );
});

afterEach(() => {
  if (realGeo) Object.defineProperty(navigator, 'geolocation', realGeo);
  else Reflect.deleteProperty(navigator, 'geolocation');
});

function renderAt(path: string) {
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }));
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const client = createApiClient({ app: 'rider', version: '0.0.0-test' });
  render(
    <QueryClientProvider client={queryClient}>
      <ApiClientProvider client={client}>
        <SessionProvider>
          <RouterProvider router={router} />
        </SessionProvider>
      </ApiClientProvider>
    </QueryClientProvider>,
  );
  return router;
}

describe('applying to deliver', () => {
  it('fills in the application, saves it and sends it for review', async () => {
    state.session = fixtures.customer();
    me = null;
    let applied: Record<string, unknown> | undefined;
    server.use(
      http.post(`${API}/rider/applications`, async ({ request }) => {
        applied = (await request.json()) as Record<string, unknown>;
        me = profile({ status: 'APPLIED', availability: null, approvedAt: null });
        return HttpResponse.json(
          { riderId: 'rdr_1', status: 'APPLIED', rider: me },
          { status: 201 },
        );
      }),
      http.post(`${API}/rider/applications/submit`, () => {
        me = profile({ status: 'UNDER_REVIEW', availability: null, approvedAt: null });
        return HttpResponse.json(me);
      }),
    );
    const user = userEvent.setup();
    renderAt('/onboarding');
    expect(await screen.findByRole('heading', { name: 'Your details' })).toBeInTheDocument();
    await expectNoAxeViolations();

    // Nothing filled in yet: the form explains what is missing.
    await user.click(screen.getByRole('button', { name: 'Save details' }));
    expect(screen.getAllByText('This field is required.').length).toBeGreaterThan(3);
    expect(applied).toBeUndefined();

    await user.type(screen.getByLabelText('Vehicle number'), 'TS07AB1234');
    await user.type(screen.getByLabelText(/^Full name/), 'Ramesh Kumar');
    await user.type(screen.getByLabelText('Date of birth'), '1998-04-02');
    await user.selectOptions(screen.getByLabelText('Gender'), 'MALE');
    await user.type(screen.getByLabelText('District'), 'Mahabubnagar');
    await user.type(screen.getByLabelText('Name'), 'Fatima');
    await user.type(screen.getByLabelText('Mobile number'), '9876500001');
    await user.click(screen.getByRole('checkbox', { name: 'I am 18 years old or older.' }));
    await user.click(screen.getByRole('button', { name: 'Save details' }));

    expect(await screen.findByText('Not sent yet')).toBeInTheDocument();
    expect(applied).toMatchObject({
      cityId: 'city_mbnr',
      vehicleType: 'MOTORCYCLE',
      vehicleRegNo: 'TS07AB1234',
      adultDeclaration: true,
      emergencyContact: { name: 'Fatima', phone: '+919876500001' },
      gigRegistration: {
        legalName: 'Ramesh Kumar',
        dateOfBirth: '1998-04-02',
        gender: 'MALE',
        portalWorkerId: null,
      },
    });

    await user.click(screen.getByRole('button', { name: 'Send for review' }));
    expect(await screen.findByText('Being reviewed')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Send for review' })).not.toBeInTheDocument();
  }, 15_000);

  it('shows the server reason against the right field', async () => {
    state.session = fixtures.customer();
    me = null;
    server.use(
      http.post(`${API}/rider/applications`, () =>
        problem(422, 'VALIDATION_FAILED', {
          fieldErrors: [{ field: 'gigRegistration.dateOfBirth', code: 'UNDERAGE' }],
        }),
      ),
    );
    const user = userEvent.setup();
    renderAt('/onboarding');
    await screen.findByRole('heading', { name: 'Your details' });
    await user.selectOptions(screen.getByLabelText('Vehicle'), 'BICYCLE');
    expect(screen.queryByLabelText('Vehicle number')).not.toBeInTheDocument();
    await user.type(screen.getByLabelText(/^Full name/), 'Ramesh Kumar');
    await user.type(screen.getByLabelText('Date of birth'), '2012-04-02');
    await user.selectOptions(screen.getByLabelText('Gender'), 'UNDISCLOSED');
    await user.type(screen.getByLabelText('District'), 'Mahabubnagar');
    await user.type(screen.getByLabelText('Name'), 'Fatima');
    await user.type(screen.getByLabelText('Mobile number'), '9876500001');
    await user.click(screen.getByRole('checkbox', { name: 'I am 18 years old or older.' }));
    await user.click(screen.getByRole('button', { name: 'Save details' }));
    expect(await screen.findByText('You must be at least 18 years old.')).toBeInTheDocument();
  }, 15_000);
});

describe('going online', () => {
  it('sends a GPS fix with the new state', async () => {
    let sent: Record<string, unknown> | undefined;
    server.use(
      http.put(`${API}/rider/availability`, async ({ request }) => {
        sent = (await request.json()) as Record<string, unknown>;
        me = profile({
          availability: {
            ...profile().availability!,
            state: 'AVAILABLE',
            lastLocation: { lat: 16.74, lng: 78.0 },
          },
        });
        return HttpResponse.json(me);
      }),
    );
    const user = userEvent.setup();
    renderAt('/');
    await user.click(await screen.findByRole('button', { name: 'Go online' }));
    expect(await screen.findByRole('button', { name: 'Go offline' })).toBeInTheDocument();
    expect(sent).toEqual({
      state: 'AVAILABLE',
      location: { lat: 16.74, lng: 78.0, accuracyM: 12 },
    });
    await expectNoAxeViolations();
  });

  it('explains when location is off', async () => {
    stubGeo(1);
    const user = userEvent.setup();
    renderAt('/');
    await user.click(await screen.findByRole('button', { name: 'Go online' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Location is off for rovo.');
  });

  it('shows the assigned delivery and the cash block', async () => {
    me = profile({
      availability: {
        ...profile().availability!,
        state: 'ON_DELIVERY',
        cashInHand: inr(210_000),
        codBlocked: true,
      },
    });
    server.use(http.get(`${API}/rider/deliveries/active`, () => HttpResponse.json(delivery())));
    renderAt('/');
    expect(await screen.findByText('Pick up from Sri Sai Tiffins')).toBeInTheDocument();
    expect(screen.getByText(/You hold ₹2,100/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open delivery' })).toHaveAttribute(
      'href',
      '/deliveries/dlv_1',
    );
  });
});

describe('a delivery', () => {
  it('walks from pickup to handover and records the cash collected', async () => {
    let d = delivery();
    const bodies: Record<string, unknown>[] = [];
    const step = (
      path: string,
      status: RiderDelivery['status'],
      patch: Partial<RiderDelivery> = {},
    ) =>
      http.post(`${API}/rider/deliveries/dlv_1/${path}`, async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>);
        d = { ...d, ...patch, status, version: d.version + 1 };
        return HttpResponse.json(d);
      });
    server.use(
      http.get(`${API}/rider/deliveries/dlv_1`, () => HttpResponse.json(d)),
      step('arrived-at-restaurant', 'AT_RESTAURANT'),
      step('picked-up', 'PICKED_UP', {
        pickup: { ...d.pickup, phone: null },
        drop: { ...d.drop, contactPhone: '+919876543210' },
      }),
      step('arrived-at-drop', 'AT_DROP'),
      step('delivered', 'DELIVERED'),
    );
    const user = userEvent.setup();
    renderAt('/deliveries/dlv_1');

    const restaurantCall = await screen.findByRole('link', { name: 'Call restaurant' });
    expect(restaurantCall).toHaveAttribute('href', 'tel:+919000000001');
    expect(screen.queryByText('+919000000001')).not.toBeInTheDocument();
    expect(screen.getByText('3 items')).toBeInTheDocument();
    await expectNoAxeViolations();

    await user.click(screen.getByRole('button', { name: "I've reached the restaurant" }));
    await user.click(await screen.findByRole('button', { name: "I've picked up the order" }));
    expect(await screen.findByRole('link', { name: 'Call Lakshmi' })).toHaveAttribute(
      'href',
      'tel:+919876543210',
    );
    expect(screen.queryByRole('link', { name: 'Call restaurant' })).not.toBeInTheDocument();
    expect(screen.getByText('Note: Ring twice')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: "I've reached the customer" }));

    const deliver = await screen.findByRole('button', { name: 'Mark delivered' });
    expect(deliver).toBeDisabled();
    await user.click(screen.getByRole('checkbox', { name: 'I collected ₹381' }));
    await user.click(deliver);
    expect(await screen.findByText('Delivered. Well done!')).toBeInTheDocument();

    expect(bodies).toHaveLength(4);
    expect(bodies.map((b) => b.expectedVersion)).toEqual([1, 2, 3, 4]);
    expect(new Set(bodies.map((b) => b.clientEventId)).size).toBe(4);
    expect(bodies[3]).toMatchObject({
      codCollected: inr(38_100),
      location: { lat: 16.74, lng: 78.0 },
    });
  }, 15_000);

  it('asks the partner to wait when the food is not ready', async () => {
    const d = delivery({ status: 'AT_RESTAURANT' });
    server.use(
      http.get(`${API}/rider/deliveries/dlv_1`, () => HttpResponse.json(d)),
      http.post(`${API}/rider/deliveries/dlv_1/picked-up`, () =>
        problem(409, 'ORDER_INVALID_TRANSITION'),
      ),
    );
    const user = userEvent.setup();
    renderAt('/deliveries/dlv_1');
    await user.click(await screen.findByRole('button', { name: "I've picked up the order" }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      "The restaurant hasn't started this order yet.",
    );
  });
});

describe('cash in hand', () => {
  it('shows the balance, the limit and the block', async () => {
    server.use(
      http.get(`${API}/rider/cash`, () =>
        HttpResponse.json({ cashInHand: inr(210_000), cashLimit: inr(200_000), codBlocked: true }),
      ),
    );
    renderAt('/cash');
    expect(await screen.findByText('₹2,100')).toBeInTheDocument();
    expect(screen.getByText('Your limit is ₹2,000.')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByRole('status')).toHaveTextContent("You've reached your limit"),
    );
    await expectNoAxeViolations();
  });
});

describe('history and profile', () => {
  const item = (n: number, over: Record<string, unknown> = {}) => ({
    id: `dlv_${n}`,
    orderCode: `RV-00000${n}`,
    status: 'DELIVERED',
    restaurantName: 'Sri Sai Tiffins',
    dropPinCode: '509001',
    distanceM: 2400,
    codCollected: inr(38_100),
    assignedAt: '2026-12-19T08:00:00Z',
    finishedAt: '2026-12-19T08:30:00Z',
    ...over,
  });

  it('shows finished deliveries with today and this week, and loads older ones', async () => {
    const cursors: (string | null)[] = [];
    server.use(
      http.get(`${API}/rider/history`, ({ request }) => {
        const cursor = new URL(request.url).searchParams.get('cursor');
        cursors.push(cursor);
        const summary = { todayDeliveries: 4, weekDeliveries: 19, todayCash: inr(152_400) };
        if (!cursor)
          return HttpResponse.json({
            items: [item(1), item(2, { status: 'CANCELLED', codCollected: null })],
            nextCursor: 'c1',
            summary,
          });
        return HttpResponse.json({
          items: [item(3, { finishedAt: '2026-12-12T08:30:00Z' })],
          nextCursor: null,
          summary,
        });
      }),
    );
    const user = userEvent.setup();
    renderAt('/history');
    expect(await screen.findByText('RV-000001', { exact: false })).toBeInTheDocument();
    expect(screen.getByText('19')).toBeInTheDocument();
    expect(screen.getByText('₹1,524')).toBeInTheDocument();
    expect(screen.getByText('Cancelled')).toBeInTheDocument();
    expect(screen.getAllByText('Cash collected: ₹381')).toHaveLength(1);
    await expectNoAxeViolations();

    await user.click(screen.getByRole('button', { name: 'Show older deliveries' }));
    expect(await screen.findByText('RV-000003', { exact: false })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Show older deliveries' })).not.toBeInTheDocument();
    expect(cursors).toEqual([null, 'c1']);
  });

  it('says when there is nothing yet', async () => {
    server.use(
      http.get(`${API}/rider/history`, () =>
        HttpResponse.json({
          items: [],
          nextCursor: null,
          summary: { todayDeliveries: 0, weekDeliveries: 0, todayCash: inr(0) },
        }),
      ),
    );
    renderAt('/history');
    expect(await screen.findByText('No deliveries yet')).toBeInTheDocument();
  });

  it('shows the profile and signs out', async () => {
    const user = userEvent.setup();
    const router = renderAt('/profile');
    expect(await screen.findByRole('heading', { name: 'Ramesh' })).toBeInTheDocument();
    expect(screen.getByText('Approved')).toBeInTheDocument();
    expect(screen.getByText('Motorcycle · TS07AB1234')).toBeInTheDocument();
    expect(screen.getByText(/Fatima ·/)).toBeInTheDocument();
    expect(screen.getByText('₹2,000')).toBeInTheDocument();
    await expectNoAxeViolations();

    await user.click(screen.getByTestId('logout-button'));
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'));
  });
});
