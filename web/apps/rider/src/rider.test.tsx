import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  createApiClient,
  type RiderDelivery,
  type RiderDocType,
  type RiderDocument,
  type RiderDocuments,
  type RiderProfile,
} from '@rovo/api-client';
import type * as UI from '@rovo/ui';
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

// jsdom has no canvas or image decoding: stand in for the browser-side image work.
vi.mock('@rovo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof UI>();
  return {
    ...actual,
    prepareImage: vi.fn(async () => ({
      blob: new Blob(['x'.repeat(2048)], { type: 'image/jpeg' }),
      contentType: 'image/jpeg',
      width: 1200,
      height: 900,
    })),
    sha256Hex: vi.fn(async () => 'a'.repeat(64)),
    putWithProgress: vi.fn(async (opts: { onProgress?: (f: number) => void }) => {
      opts.onProgress?.(1);
    }),
  };
});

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
    undeliverable: {
      request: null,
      reply: null,
      callAttempts: 0,
      callsRequired: 2,
      waitUntil: null,
    },
    ...over,
  };
}

function riderDoc(over: Partial<RiderDocument> = {}): RiderDocument {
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
    createdAt: '2026-12-20T05:00:00Z',
    ...over,
  };
}

/** What the API answers for GET /rider/documents, worked out as the server does. */
function documents(): RiderDocuments {
  const pedal = me?.vehicleType === 'BICYCLE' || me?.vehicleType === 'EV_CYCLE';
  const reqs: { code: RiderDocuments['requirements'][number]['code']; docTypes: RiderDocType[] }[] =
    [{ code: 'SELFIE', docTypes: ['SELFIE'] }];
  if (pedal) reqs.push({ code: 'ID_PROOF', docTypes: ['PAN_CARD', 'OTHER_OVD'] });
  else
    reqs.push(
      { code: 'DRIVING_LICENSE', docTypes: ['DRIVING_LICENSE'] },
      { code: 'VEHICLE_RC', docTypes: ['VEHICLE_RC'] },
    );
  const rank = { APPROVED: 3, PENDING: 2, REJECTED: 1, SUPERSEDED: 0 } as const;
  return {
    items: docs,
    requirements: reqs.map((r) => {
      const best = docs
        .filter((d) => r.docTypes.includes(d.docType))
        .sort((a, b) => rank[b.status] - rank[a.status])[0];
      return {
        ...r,
        status: best && best.status !== 'SUPERSEDED' ? best.status : ('MISSING' as const),
      };
    }),
  };
}

let state: FakeAuthState;
let me: RiderProfile | null;
let docs: RiderDocument[];
let filed: { docType: string; fileId: string }[];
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
  docs = [];
  filed = [];
  stubGeo();
  server.use(
    ...authHandlers(state),
    http.get(`${API}/rider/documents`, () => HttpResponse.json(documents())),
    http.post(`${API}/kyc/uploads`, () =>
      HttpResponse.json({
        fileId: `file_${filed.length + 1}`,
        uploadUrl: 'https://storage.test/kyc/file',
        uploadMethod: 'PUT',
        uploadHeaders: { 'Content-Type': 'image/jpeg' },
        expiresAt: new Date(Date.now() + 300_000).toISOString(),
      }),
    ),
    http.post(`${API}/uploads/:id/complete`, ({ params }) =>
      HttpResponse.json({
        id: params.id,
        purpose: 'KYC_DOC',
        status: 'READY',
        contentType: 'image/jpeg',
        sizeBytes: 2048,
        width: 1200,
        height: 900,
        url: null,
      }),
    ),
    http.post(`${API}/rider/documents`, async ({ request }) => {
      const body = (await request.json()) as { docType: RiderDocType; fileId: string };
      filed.push(body);
      const doc = riderDoc({
        id: `doc_${filed.length}`,
        docType: body.docType,
        fileId: body.fileId,
      });
      docs = [doc, ...docs.filter((d) => d.docType !== body.docType || d.status === 'REJECTED')];
      return HttpResponse.json(doc, { status: 201 });
    }),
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
    // Documents come next: sending waits until each one is uploaded.
    expect(await screen.findByRole('heading', { name: 'Documents' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Send for review' })).toBeDisabled();
    expect(
      screen.getByText('Upload all the documents above, then send your application.'),
    ).toBeInTheDocument();
    for (const code of ['SELFIE', 'DRIVING_LICENSE', 'VEHICLE_RC']) {
      await user.upload(
        screen.getByTestId(`file-${code}`),
        new File(['photo'], `${code}.jpg`, { type: 'image/jpeg' }),
      );
      await waitFor(() => expect(filed.map((f) => f.docType)).toContain(code));
    }
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Send for review' })).toBeEnabled(),
    );
    expect(screen.getAllByText('Uploaded, waiting for review')).toHaveLength(3);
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
    expect(screen.queryByTestId('file-SELFIE')).not.toBeInTheDocument();
  }, 20_000);

  it('shows what ops asked to change and takes a new photo ID', async () => {
    state.session = fixtures.customer();
    me = profile({
      status: 'CHANGES_REQUESTED',
      statusReason: 'Please add a clear photo of your ID.',
      vehicleType: 'BICYCLE',
      vehicleRegNo: null,
      availability: null,
      approvedAt: null,
    });
    docs = [
      riderDoc({ id: 'doc_1', status: 'APPROVED' }),
      riderDoc({
        id: 'doc_2',
        docType: 'PAN_CARD',
        status: 'REJECTED',
        rejectionReason: 'The number is not readable',
      }),
    ];
    const user = userEvent.setup();
    renderAt('/onboarding');
    expect(await screen.findByText('Changes needed')).toBeInTheDocument();
    expect(screen.getByText('Please add a clear photo of your ID.')).toBeInTheDocument();
    expect(await screen.findByText('Reason: The number is not readable')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Send for review' })).toBeDisabled();
    // An approved document needs nothing more.
    expect(screen.queryByTestId('file-SELFIE')).not.toBeInTheDocument();
    await expectNoAxeViolations();

    await user.selectOptions(screen.getByLabelText('Which document'), 'OTHER_OVD');
    await user.upload(
      screen.getByTestId('file-ID_PROOF'),
      new File(['photo'], 'voter.jpg', { type: 'image/jpeg' }),
    );
    await waitFor(() => expect(filed).toEqual([{ docType: 'OTHER_OVD', fileId: 'file_1' }]));
    expect(
      await screen.findByText(/^Voter ID, passport or other government ID uploaded on/),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Send for review' })).toBeEnabled(),
    );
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

describe("can't deliver", () => {
  const atDoor = (over: Partial<RiderDelivery['undeliverable']> = {}) =>
    delivery({
      status: 'AT_DROP',
      undeliverable: { ...delivery().undeliverable, ...over },
      drop: { ...delivery().drop, contactPhone: '+919876543210' },
    });

  it('asks for two calls and a wait before "doesn\'t answer", then waits for the team (axe)', async () => {
    let d = atDoor({ waitUntil: new Date(Date.now() - 1000).toISOString() });
    let reported: unknown;
    let calls = 0;
    server.use(
      http.get(`${API}/rider/deliveries/:id`, () => HttpResponse.json(d)),
      http.post(`${API}/rider/deliveries/:id/call-attempts`, () => {
        calls += 1;
        d = atDoor({ ...d.undeliverable, callAttempts: calls });
        return HttpResponse.json({ callAttempts: calls });
      }),
      http.post(`${API}/rider/deliveries/:id/undeliverable-requests`, async ({ request }) => {
        reported = await request.json();
        d = atDoor({
          ...d.undeliverable,
          request: {
            reasonCode: 'CUSTOMER_UNREACHABLE',
            note: null,
            requestedAt: new Date().toISOString(),
          },
        });
        return HttpResponse.json(d);
      }),
    );
    const user = userEvent.setup();
    renderAt('/deliveries/dlv_1');
    await user.click(await screen.findByRole('button', { name: "Can't deliver" }));
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
    const send = screen.getByRole('button', { name: 'Tell the rovo team' });
    await user.click(send);
    expect(screen.getByText('Choose a reason.')).toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: "Customer doesn't answer" }));
    expect(send).toBeDisabled();
    expect(screen.getByText(/0 of 2 calls made/)).toBeInTheDocument();
    await expectNoAxeViolations();

    await user.click(screen.getByRole('button', { name: 'Go back' }));
    const call = screen.getByRole('link', { name: 'Call Lakshmi' });
    await user.click(call);
    await user.click(call);
    await waitFor(() => expect(calls).toBe(2));
    await user.click(screen.getByRole('button', { name: "Can't deliver" }));
    await user.click(await screen.findByRole('radio', { name: "Customer doesn't answer" }));
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Tell the rovo team' })).toBeEnabled(),
    );
    await user.click(screen.getByRole('button', { name: 'Tell the rovo team' }));
    expect(
      await screen.findByRole('heading', { name: 'The rovo team is checking' }),
    ).toBeInTheDocument();
    expect(reported).toEqual({ reasonCode: 'CUSTOMER_UNREACHABLE', note: null });
    expect(screen.queryByRole('button', { name: 'Mark delivered' })).not.toBeInTheDocument();
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('needs a note for an unsafe place and says how long to wait', async () => {
    server.use(
      http.get(`${API}/rider/deliveries/:id`, () =>
        HttpResponse.json(
          atDoor({
            callAttempts: 2,
            waitUntil: new Date(Date.now() + 5 * 60_000).toISOString(),
          }),
        ),
      ),
    );
    const user = userEvent.setup();
    renderAt('/deliveries/dlv_1');
    await user.click(await screen.findByRole('button', { name: "Can't deliver" }));
    await user.click(await screen.findByRole('radio', { name: "Customer doesn't answer" }));
    expect(screen.getByText(/^Wait at the address until/)).toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: "This place isn't safe" }));
    await user.click(screen.getByRole('button', { name: 'Tell the rovo team' }));
    expect(screen.getByText('Tell us what happened.')).toBeInTheDocument();
  });

  it("shows the team's answer and lets the partner deliver again", async () => {
    server.use(
      http.get(`${API}/rider/deliveries/:id`, () =>
        HttpResponse.json(atDoor({ reply: 'They are coming down now' })),
      ),
    );
    renderAt('/deliveries/dlv_1');
    expect(
      await screen.findByText('The rovo team says: They are coming down now'),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Mark delivered' })).toBeInTheDocument();
  });

  it('says no cash is counted once the delivery is closed', async () => {
    server.use(
      http.get(`${API}/rider/deliveries/:id`, () =>
        HttpResponse.json(delivery({ status: 'FAILED' })),
      ),
    );
    renderAt('/deliveries/dlv_1');
    expect(
      await screen.findByText('This delivery is closed as not delivered.'),
    ).toBeInTheDocument();
    expect(screen.getByText(/No cash is counted for this order/)).toBeInTheDocument();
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
