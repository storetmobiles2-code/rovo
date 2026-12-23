import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  type AdminDelivery,
  createApiClient,
  type RiderDocument,
  type RiderProfile,
} from '@rovo/api-client';
import { ApiClientProvider } from '@rovo/api-client/react';
import { SessionProvider } from '@rovo/auth';
import {
  cleanup,
  expectNoAxeViolations,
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
import { createAdminRouter } from '../router';

const problem = (status: number, code: string, extra: Record<string, unknown> = {}) =>
  HttpResponse.json(
    { type: `/problems/${code.toLowerCase()}`, title: code, status, code, ...extra },
    { status, headers: { 'Content-Type': 'application/problem+json' } },
  );

const inr = (amountPaise: number) => ({ amountPaise, currency: 'INR' as const });

function rider(over: Partial<RiderProfile> = {}): RiderProfile {
  return {
    id: 'rdr_1',
    userId: 'usr_r1',
    cityId: 'city_mbnr',
    status: 'UNDER_REVIEW',
    statusReason: null,
    vehicleType: 'MOTORCYCLE',
    vehicleRegNo: 'TS07AB1234',
    emergencyContact: { name: 'Fatima', phone: '+919876500001' },
    legalName: 'Ravi Kumar',
    dateOfBirth: '1998-04-02',
    gender: null,
    residentialState: 'Telangana',
    residentialDistrict: 'Mahabubnagar',
    portalWorkerIdLast4: '4321',
    cashLimit: inr(200_000),
    approvedAt: null,
    version: 2,
    createdAt: '2026-12-15T10:00:00Z',
    availability: null,
    name: 'Ravi',
    phone: '+919999900021',
    ...over,
  };
}

function doc(over: Partial<RiderDocument> = {}): RiderDocument {
  return {
    id: 'doc_1',
    riderId: 'rdr_1',
    docType: 'SELFIE',
    fileId: 'file_1',
    docNumberLast4: null,
    validUntil: null,
    status: 'PENDING',
    rejectionReason: null,
    reviewedAt: null,
    createdAt: '2026-12-19T10:00:00Z',
    ...over,
  };
}

const online = (cash: number, lat = 16.74, lng = 78.0) => ({
  state: 'AVAILABLE' as const,
  onlineSince: '2026-12-17T08:00:00Z',
  lastLocation: { lat, lng },
  lastLocationAt: '2026-12-17T08:05:00Z',
  activeDeliveryCount: 0,
  cashInHand: inr(cash),
  codBlocked: false,
});

function delivery(over: Partial<AdminDelivery> = {}): AdminDelivery {
  return {
    id: 'dlv_1',
    orderId: 'ord_1',
    orderCode: 'RV-1042',
    cityId: 'city_mbnr',
    status: 'UNASSIGNED',
    orderStatus: 'ACCEPTED',
    restaurantName: 'Sri Sai Tiffins',
    pickupLocation: { lat: 16.7392, lng: 77.9935 },
    dropPinCode: '509001',
    distanceM: 2400,
    cod: { required: true, amount: inr(38_100) },
    total: inr(38_100),
    rider: null,
    prepMinutes: 20,
    acceptedAt: new Date(Date.now() - 4 * 60_000).toISOString(),
    assignedAt: null,
    readyAt: null,
    pickedUpAt: null,
    deliveredAt: null,
    createdAt: new Date(Date.now() - 5 * 60_000).toISOString(),
    version: 1,
    undeliverableRequest: null,
    ...over,
  };
}

interface Fake {
  rider: RiderProfile;
  online: RiderProfile[];
  delivery: AdminDelivery;
  steppedUp: boolean;
  approveMissing?: string[];
  bodies: Record<string, unknown>;
  queries: string[];
}

let auth: FakeAuthState;
let fake: Fake;
const server = setupMsw();

function handlers(f: Fake) {
  return [
    http.get(`${API}/admin/riders`, ({ request }) => {
      const qs = new URL(request.url).searchParams;
      f.queries.push(`riders?${qs.toString()}`);
      const items = qs.get('state') === 'AVAILABLE' ? f.online : [f.rider];
      return HttpResponse.json({ items, nextCursor: null });
    }),
    http.get(`${API}/admin/riders/:id`, () => HttpResponse.json(f.rider)),
    http.post(`${API}/auth/admin/step-up`, () => {
      f.steppedUp = true;
      return HttpResponse.json({ stepUpExpiresAt: new Date(Date.now() + 300_000).toISOString() });
    }),
    http.post(`${API}/admin/riders/:id/approve`, () => {
      if (!f.steppedUp) return problem(401, 'STEP_UP_REQUIRED');
      if (f.approveMissing) return problem(422, 'KYC_INCOMPLETE', { missing: f.approveMissing });
      f.rider = {
        ...f.rider,
        status: 'ACTIVE',
        approvedAt: '2026-12-17T09:00:00Z',
        availability: { ...online(0), state: 'OFFLINE', lastLocation: null },
      };
      return HttpResponse.json(f.rider);
    }),
    http.get(`${API}/admin/rider-documents/:id/view`, () =>
      f.steppedUp
        ? new HttpResponse(new Uint8Array([0xff, 0xd8, 0xff]), {
            headers: { 'Content-Type': 'image/jpeg' },
          })
        : problem(401, 'STEP_UP_REQUIRED'),
    ),
    http.post(`${API}/admin/rider-documents/:id/decision`, async ({ request, params }) => {
      const body = (await request.json()) as { decision: 'APPROVED' | 'REJECTED' };
      f.bodies.decision = body;
      const docs = f.rider.documents!;
      const items = docs.items.map((d) =>
        d.id === params.id ? { ...d, status: body.decision } : d,
      );
      f.rider = { ...f.rider, documents: { ...docs, items } };
      return HttpResponse.json(items.find((d) => d.id === params.id));
    }),
    http.post(`${API}/admin/riders/:id/request-changes`, async ({ request }) => {
      const body = (await request.json()) as { reason: string };
      f.bodies.changes = body;
      f.rider = { ...f.rider, status: 'CHANGES_REQUESTED', statusReason: body.reason };
      return HttpResponse.json(f.rider);
    }),
    http.post(`${API}/admin/riders/:id/reject`, async ({ request }) => {
      f.bodies.reject = await request.json();
      f.rider = { ...f.rider, status: 'REJECTED' };
      return HttpResponse.json(f.rider);
    }),
    http.post(`${API}/admin/riders/:id/cash-adjustments`, async ({ request }) => {
      const body = (await request.json()) as {
        amount: { amountPaise: number };
        direction: string;
      };
      f.bodies.cash = body;
      const held = f.rider.availability?.cashInHand.amountPaise ?? 0;
      const next = body.direction === 'DECREASE' ? held - body.amount.amountPaise : held;
      f.rider = {
        ...f.rider,
        availability: { ...online(next), state: 'OFFLINE', lastLocation: null },
      };
      return HttpResponse.json(f.rider);
    }),
    http.get(`${API}/admin/deliveries`, () =>
      HttpResponse.json({ items: [f.delivery], nextCursor: null }),
    ),
    http.post(`${API}/admin/deliveries/:id/assign`, async ({ request }) => {
      const body = (await request.json()) as { riderId: string; overrideCashLimit?: boolean };
      f.bodies.assign = body;
      if (body.riderId === 'rdr_full' && !body.overrideCashLimit)
        return problem(422, 'RIDER_CASH_LIMIT_REACHED');
      const r = f.online.find((x) => x.id === body.riderId);
      f.delivery = {
        ...f.delivery,
        status: 'ASSIGNED',
        rider: { id: body.riderId, name: r?.name ?? null, phone: r?.phone ?? null },
      };
      return HttpResponse.json(f.delivery);
    }),
    http.post(`${API}/admin/deliveries/:id/unassign`, async ({ request }) => {
      f.bodies.unassign = await request.json();
      f.delivery = { ...f.delivery, status: 'UNASSIGNED', rider: null };
      return HttpResponse.json(f.delivery);
    }),
    http.post(`${API}/admin/deliveries/:id/undeliverable/:verb`, async ({ request, params }) => {
      f.bodies[String(params.verb)] = await request.json();
      f.delivery = {
        ...f.delivery,
        undeliverableRequest: null,
        ...(params.verb === 'confirm' ? { status: 'FAILED', orderStatus: 'UNDELIVERABLE' } : {}),
      };
      return HttpResponse.json(f.delivery);
    }),
  ];
}

beforeEach(() => {
  auth = createAuthState({ session: fixtures.admin() });
  fake = {
    rider: rider(),
    online: [
      rider({
        id: 'rdr_far',
        name: 'Yadagiri',
        status: 'ACTIVE',
        vehicleType: 'BICYCLE',
        availability: online(0, 16.8, 78.1),
      }),
      rider({ id: 'rdr_full', name: 'Saleem', status: 'ACTIVE', availability: online(210_000) }),
    ],
    delivery: delivery(),
    steppedUp: false,
    bodies: {},
    queries: [],
  };
  server.use(...authHandlers(auth), ...handlers(fake));
  // jsdom has no object URLs; the viewer only needs a string back.
  URL.createObjectURL = vi.fn(() => 'blob:https://admin.rovo.test/img-1');
  URL.revokeObjectURL = vi.fn();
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

async function stepUp(user: ReturnType<typeof userEvent.setup>) {
  const form = await screen.findByTestId('step-up-form');
  await user.type(within(form).getByLabelText('Authenticator code'), '654321');
  await user.click(within(form).getByRole('button', { name: 'Confirm' }));
}

describe('admin delivery partners', () => {
  it('lists partners waiting for review and opens one (axe)', async () => {
    const user = userEvent.setup();
    const router = renderAt('/riders');
    const link = await screen.findByRole('link', { name: 'Ravi' }, { timeout: 5000 });
    expect(fake.queries[0]).toBe('riders?status=UNDER_REVIEW');
    await expectNoAxeViolations();
    await user.click(link);
    await waitFor(() => expect(router.state.location.pathname).toBe('/riders/rdr_1'));
  });

  it('approves after step-up and lists what is missing (axe)', async () => {
    const user = userEvent.setup();
    fake.approveMissing = ['VEHICLE_REG_NO'];
    renderAt('/riders/rdr_1');
    expect(await screen.findByRole('heading', { level: 1, name: 'Ravi' })).toBeInTheDocument();
    await expectNoAxeViolations();
    await user.click(screen.getByRole('button', { name: 'Approve partner' }));
    const dialog = await screen.findByRole('dialog', { name: 'Approve Ravi?' });
    await user.click(within(dialog).getByRole('button', { name: 'Approve partner' }));
    await stepUp(user);
    expect(await within(dialog).findByText('Vehicle registration number')).toBeInTheDocument();

    fake.approveMissing = undefined;
    await user.click(within(dialog).getByRole('button', { name: 'Approve partner' }));
    expect(await screen.findByText('Active')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Suspend' })).toBeInTheDocument();
  });

  it('reviews documents and sends the application back for changes (axe)', async () => {
    const user = userEvent.setup();
    fake.rider = rider({
      documents: {
        items: [
          doc(),
          doc({
            id: 'doc_2',
            docType: 'DRIVING_LICENSE',
            docNumberLast4: '2345',
            validUntil: '2030-01-31',
          }),
        ],
        requirements: [
          { code: 'SELFIE', docTypes: ['SELFIE'], status: 'PENDING' },
          { code: 'DRIVING_LICENSE', docTypes: ['DRIVING_LICENSE'], status: 'PENDING' },
          { code: 'VEHICLE_RC', docTypes: ['VEHICLE_RC'], status: 'MISSING' },
        ],
      },
    });
    renderAt('/riders/rdr_1');
    expect(await screen.findByRole('heading', { name: 'Documents' })).toBeInTheDocument();
    expect(screen.getByText('Vehicle RC: missing')).toBeInTheDocument();
    expect(screen.getByText(/Number ending 2345/)).toBeInTheDocument();
    await expectNoAxeViolations();

    // Viewing a photo needs a fresh step-up.
    await user.click(screen.getByRole('button', { name: 'View Driving licence' }));
    await stepUp(user);
    const viewer = await screen.findByRole('dialog', { name: 'Driving licence' });
    expect(
      within(viewer).getByRole('img', { name: 'Driving licence filed by Ravi' }),
    ).toBeInTheDocument();
    await user.keyboard('{Escape}');

    await user.click(screen.getByRole('button', { name: 'Approve Driving licence' }));
    await waitFor(() =>
      expect(fake.bodies.decision).toEqual({ decision: 'APPROVED', reason: null }),
    );

    // The RC is missing, so ops send the application back with a note for the partner.
    await user.click(screen.getByRole('button', { name: 'Send back for changes' }));
    const dialog = await screen.findByRole('dialog', { name: "Send Ravi's application back" });
    await user.type(
      within(dialog).getByLabelText('What should they change?'),
      'Please add a photo of your vehicle RC.',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Send back for changes' }));
    await waitFor(() =>
      expect(fake.bodies.changes).toEqual({ reason: 'Please add a photo of your vehicle RC.' }),
    );
    expect(await screen.findByText('Please add a photo of your vehicle RC.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Send back for changes' })).not.toBeInTheDocument();
  });

  it('rejects with a reason', async () => {
    const user = userEvent.setup();
    renderAt('/riders/rdr_1');
    await user.click(await screen.findByRole('button', { name: 'Reject application' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(
      within(dialog).getByLabelText('Why is the application rejected?'),
      'Licence photo does not match',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Reject application' }));
    await waitFor(() =>
      expect(fake.bodies.reject).toEqual({ reason: 'Licence photo does not match' }),
    );
    expect(await screen.findByText('Rejected')).toBeInTheDocument();
  });

  it('records cash a partner handed in', async () => {
    const user = userEvent.setup();
    fake.rider = rider({
      status: 'ACTIVE',
      availability: { ...online(95_000), state: 'OFFLINE', lastLocation: null },
    });
    renderAt('/riders/rdr_1');
    expect(await screen.findByText('₹950')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Record cash' }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(within(dialog).getByText('Enter an amount above zero.')).toBeInTheDocument();
    await user.type(within(dialog).getByLabelText('Amount in rupees'), '500');
    await user.type(within(dialog).getByLabelText('Reason'), 'Handed in at the office');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(fake.bodies.cash).toEqual({
        direction: 'DECREASE',
        amount: { amountPaise: 50_000, currency: 'INR' },
        reason: 'Handed in at the office',
      }),
    );
    expect(await screen.findByText('₹450')).toBeInTheDocument();
  });

  it('lets finance look but not act', async () => {
    auth.session = {
      ...fixtures.admin(),
      roles: [{ role: 'ADMIN_FINANCE', cityId: 'city_mbnr', restaurantId: null }],
    };
    renderAt('/riders/rdr_1');
    expect(
      await screen.findByText('Only operations and super admins can review partners.'),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Approve partner' })).not.toBeInTheDocument();
  });
});

describe('admin dispatch board', () => {
  it('assigns the nearest partner, asking before going over a cash limit (axe)', async () => {
    const user = userEvent.setup();
    renderAt('/dispatch');
    expect(await screen.findByText('RV-1042', {}, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.getByText('₹381')).toBeInTheDocument();
    await expectNoAxeViolations();

    await user.click(screen.getByRole('button', { name: 'Assign order RV-1042' }));
    const dialog = await screen.findByRole('dialog', { name: 'Assign order RV-1042' });
    const options = await within(dialog).findAllByRole('radio');
    // Saleem is next to the restaurant, Yadagiri about 12 km out.
    expect(options[0]).toHaveAccessibleName(/Saleem/);
    await expectNoAxeViolations();

    await user.click(within(dialog).getByRole('button', { name: 'Assign' }));
    expect(within(dialog).getByText('Choose a partner.')).toBeInTheDocument();
    await user.click(options[0]!);
    await user.type(within(dialog).getByLabelText('Reason'), 'Nearest partner');
    await user.click(within(dialog).getByRole('button', { name: 'Assign' }));
    expect(
      await within(dialog).findByText('This partner holds too much cash for another cash order.'),
    ).toBeInTheDocument();
    await user.click(within(dialog).getByRole('checkbox', { name: /Assign anyway/ }));
    await user.click(within(dialog).getByRole('button', { name: 'Assign' }));
    await waitFor(() =>
      expect(fake.bodies.assign).toEqual({
        riderId: 'rdr_full',
        reason: 'Nearest partner',
        overrideCashLimit: true,
      }),
    );
    expect(await screen.findByText(/^Saleem/)).toBeInTheDocument();
    expect(
      await screen.findByRole('button', { name: 'Unassign order RV-1042' }),
    ).toBeInTheDocument();
  });

  it('unassigns with a reason', async () => {
    const user = userEvent.setup();
    fake.delivery = delivery({
      status: 'ASSIGNED',
      rider: { id: 'rdr_far', name: 'Yadagiri', phone: '+919999900024' },
    });
    renderAt('/dispatch');
    await user.click(
      await screen.findByRole('button', { name: 'Unassign order RV-1042' }, { timeout: 5000 }),
    );
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText('Reason'), 'Bike broke down');
    await user.click(within(dialog).getByRole('button', { name: 'Unassign' }));
    await waitFor(() => expect(fake.bodies.unassign).toEqual({ reason: 'Bike broke down' }));
    expect(await screen.findByRole('button', { name: 'Assign order RV-1042' })).toBeInTheDocument();
  });

  it('takes a partner who broke down offline when unassigning', async () => {
    const user = userEvent.setup();
    fake.delivery = delivery({
      status: 'AT_RESTAURANT',
      rider: { id: 'rdr_far', name: 'Yadagiri', phone: null },
    });
    renderAt('/dispatch');
    await user.click(
      await screen.findByRole('button', { name: 'Unassign order RV-1042' }, { timeout: 5000 }),
    );
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText('Reason'), 'Accident');
    await user.click(within(dialog).getByRole('checkbox', { name: /can't carry on/ }));
    await user.click(within(dialog).getByRole('button', { name: 'Unassign' }));
    await waitFor(() =>
      expect(fake.bodies.unassign).toEqual({ reason: 'Accident', riderOffline: true }),
    );
  });

  it("marks a delivery the partner can't hand over and answers it (axe)", async () => {
    const user = userEvent.setup();
    const stuck = () =>
      delivery({
        status: 'AT_DROP',
        orderStatus: 'PICKED_UP',
        rider: { id: 'rdr_far', name: 'Yadagiri', phone: '+919999900024' },
        undeliverableRequest: {
          reasonCode: 'CUSTOMER_UNREACHABLE',
          note: 'Nobody opens the gate',
          requestedAt: new Date(Date.now() - 7 * 60_000).toISOString(),
          callAttempts: 2,
          atDropAt: new Date(Date.now() - 20 * 60_000).toISOString(),
        },
      });
    fake.delivery = stuck();
    renderAt('/dispatch');
    expect(await screen.findByText("Can't deliver", {}, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.getByText("Customer can't be reached at the address")).toBeInTheDocument();
    expect(screen.getByText('“Nobody opens the gate”')).toBeInTheDocument();
    expect(screen.getByText(/2 calls to the customer/)).toBeInTheDocument();
    expect(screen.getByText('Waiting more than 5 minutes')).toBeInTheDocument();
    await expectNoAxeViolations();

    await user.click(screen.getByRole('button', { name: 'Try order RV-1042 again' }));
    let dialog = await screen.findByRole('dialog');
    await user.type(
      within(dialog).getByLabelText('Message to the delivery partner'),
      'They are coming down',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(fake.bodies.reject).toEqual({ note: 'They are coming down' }));
    await waitFor(() => expect(screen.queryByText("Can't deliver")).not.toBeInTheDocument());

    cleanup();
    fake.delivery = stuck();
    renderAt('/dispatch');
    await user.click(
      await screen.findByRole('button', { name: 'Close order RV-1042 as undeliverable' }),
    );
    dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByLabelText('Whose fault is it?')).toHaveValue('CUSTOMER');
    expect(within(dialog).getByText(/paid as if the order was delivered/)).toBeInTheDocument();
    await expectNoAxeViolations();
    await user.click(within(dialog).getByRole('button', { name: 'Close as undeliverable' }));
    await waitFor(() =>
      expect(fake.bodies.confirm).toEqual({ faultParty: 'CUSTOMER', note: null }),
    );
  });
});
