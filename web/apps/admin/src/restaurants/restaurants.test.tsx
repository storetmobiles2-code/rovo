import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { type AdminRestaurant, createApiClient, type KycDocument } from '@rovo/api-client';
import { ApiClientProvider } from '@rovo/api-client/react';
import { SessionProvider } from '@rovo/auth';
import { expectNoAxeViolations, render, screen, userEvent, waitFor, within } from '@rovo/testing';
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

function doc(over: Partial<KycDocument> = {}): KycDocument {
  return {
    id: 'doc_fssai',
    restaurantId: 'rst_1',
    docType: 'FSSAI_LICENSE',
    fileId: 'file_1',
    docNumberLast4: '1234',
    validUntil: '2030-01-01',
    status: 'PENDING',
    rejectionReason: null,
    reviewedAt: null,
    createdAt: '2026-12-01T10:00:00Z',
    ...over,
  };
}

function restaurant(over: Partial<AdminRestaurant> = {}): AdminRestaurant {
  return {
    id: 'rst_1',
    name: 'Sri Sai Tiffins',
    slug: 'sri-sai-tiffins',
    status: 'SUBMITTED',
    statusReason: null,
    reviewNote: null,
    dietType: 'PURE_VEG',
    cuisineCodes: ['SOUTH_INDIAN'],
    legalName: 'Sri Sai Foods',
    phone: '+919876543210',
    addressLine: 'Shop 4, Main Road',
    pinCode: '509001',
    cityId: 'city_mbnr',
    zoneId: 'zone_1',
    fssaiLicenseNo: '12345678901234',
    fssaiValidUntil: '2030-01-01',
    agreementVersion: '2026-11',
    submittedAt: '2026-12-10T10:00:00Z',
    approvedAt: null,
    createdAt: '2026-12-01T10:00:00Z',
    acceptingOrders: false,
    maxDeliveryRadiusM: 5000,
    menuItems: 0,
    owner: { userId: 'usr_1', name: 'Ravi', phone: '+919876500000' },
    kycDocuments: [
      doc(),
      doc({ id: 'doc_pan', docType: 'PAN_CARD', docNumberLast4: '234F', validUntil: null }),
    ],
    version: 4,
    ...over,
  } as AdminRestaurant;
}

interface Fake {
  restaurant: AdminRestaurant;
  steppedUp: boolean;
  bodies: Record<string, unknown>;
  listQueries: string[];
  approveMissing?: string[];
}

let auth: FakeAuthState;
let fake: Fake;
const server = setupMsw();

function handlers(f: Fake) {
  return [
    http.get(`${API}/admin/restaurant-applications`, ({ request }) => {
      f.listQueries.push(`applications?${new URL(request.url).searchParams.toString()}`);
      return HttpResponse.json({ items: [f.restaurant], nextCursor: null });
    }),
    http.get(`${API}/admin/restaurants`, ({ request }) => {
      f.listQueries.push(`restaurants?${new URL(request.url).searchParams.toString()}`);
      return HttpResponse.json({
        items: [{ ...f.restaurant, kycDocuments: undefined }],
        nextCursor: null,
      });
    }),
    http.get(`${API}/admin/restaurants/:id`, () => HttpResponse.json(f.restaurant)),
    http.post(`${API}/auth/admin/step-up`, async ({ request }) => {
      const body = (await request.json()) as { totp: string };
      if (body.totp !== '654321') return problem(401, 'MFA_INVALID');
      f.steppedUp = true;
      return HttpResponse.json({ stepUpExpiresAt: new Date(Date.now() + 300_000).toISOString() });
    }),
    http.get(`${API}/admin/kyc/:id/view`, () =>
      f.steppedUp
        ? new HttpResponse(new Uint8Array([0xff, 0xd8, 0xff]), {
            headers: { 'Content-Type': 'image/jpeg' },
          })
        : problem(401, 'STEP_UP_REQUIRED'),
    ),
    http.post(`${API}/admin/kyc/:id/decision`, async ({ request, params }) => {
      const body = (await request.json()) as {
        decision: KycDocument['status'];
        reason: string | null;
      };
      f.bodies.decision = { id: params.id, ...body, key: request.headers.get('Idempotency-Key') };
      const updated = doc({
        id: String(params.id),
        status: body.decision,
        rejectionReason: body.reason,
      });
      return HttpResponse.json(updated);
    }),
    http.post(`${API}/admin/restaurants/:id/approve`, () => {
      if (!f.steppedUp) return problem(401, 'STEP_UP_REQUIRED');
      if (f.approveMissing) return problem(422, 'KYC_INCOMPLETE', { missing: f.approveMissing });
      f.restaurant = { ...f.restaurant, status: 'ACTIVE', approvedAt: '2026-12-14T09:00:00Z' };
      return HttpResponse.json(f.restaurant);
    }),
    http.post(`${API}/admin/restaurants/:id/request-changes`, async ({ request }) => {
      f.bodies.requestChanges = await request.json();
      f.restaurant = {
        ...f.restaurant,
        status: 'CHANGES_REQUESTED',
        reviewNote: (f.bodies.requestChanges as { reason: string }).reason,
      };
      return HttpResponse.json(f.restaurant);
    }),
    http.post(`${API}/admin/restaurants/:id/reject`, async ({ request }) => {
      f.bodies.reject = await request.json();
      f.restaurant = { ...f.restaurant, status: 'REJECTED' };
      return HttpResponse.json(f.restaurant);
    }),
  ];
}

beforeEach(() => {
  auth = createAuthState({ session: fixtures.admin() });
  fake = { restaurant: restaurant(), steppedUp: false, bodies: {}, listQueries: [] };
  server.use(...authHandlers(auth), ...handlers(fake));
  // jsdom has no object URLs; the viewer only needs a string back.
  URL.createObjectURL = vi.fn(() => 'blob:https://admin.rovo.test/img-1');
  URL.revokeObjectURL = vi.fn();
});

afterEach(() => {
  vi.restoreAllMocks();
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

async function stepUp(user: ReturnType<typeof userEvent.setup>, code = '654321') {
  const form = await screen.findByTestId('step-up-form');
  await user.type(within(form).getByLabelText('Authenticator code'), code);
  await user.click(within(form).getByRole('button', { name: 'Confirm' }));
}

describe('admin restaurants', () => {
  it('lists submitted applications and searches all restaurants (axe)', async () => {
    const user = userEvent.setup();
    const router = renderAt('/restaurants');
    // First test in the file: it pays the cold start (session check, first render), which can pass 1 s on CI.
    const link = await screen.findByRole('link', { name: 'Sri Sai Tiffins' }, { timeout: 5000 });
    expect(fake.listQueries[0]).toBe('applications?status=SUBMITTED&limit=50');
    await expectNoAxeViolations();

    await user.click(screen.getByRole('button', { name: 'All restaurants' }));
    await user.type(screen.getByLabelText('Search by name, slug or phone'), 'sai');
    await user.click(screen.getByRole('button', { name: 'Search' }));
    await waitFor(() => expect(fake.listQueries).toContain('restaurants?q=sai&limit=50'));

    await user.click(
      link.isConnected ? link : await screen.findByRole('link', { name: 'Sri Sai Tiffins' }),
    );
    await waitFor(() => expect(router.state.location.pathname).toBe('/restaurants/rst_1'));
  });

  it('shows the profile and KYC documents (axe)', async () => {
    renderAt('/restaurants/rst_1');
    expect(
      await screen.findByRole('heading', { level: 1, name: 'Sri Sai Tiffins' }),
    ).toBeInTheDocument();
    expect(screen.getByText('Sri Sai Foods')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'FSSAI licence' })).toBeInTheDocument();
    expect(screen.getByText(/Number ending 234F/)).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('asks for a step-up before showing a KYC image, without refreshing the session', async () => {
    const user = userEvent.setup();
    renderAt('/restaurants/rst_1');
    await user.click(await screen.findByRole('button', { name: 'View FSSAI licence' }));
    await stepUp(user, '111111');
    expect(await screen.findByText(/code is not correct|wrong|invalid/i)).toBeInTheDocument();
    await stepUp(user);
    const img = await screen.findByRole('img', { name: 'FSSAI licence filed by Sri Sai Tiffins' });
    expect(img).toHaveAttribute('src', 'blob:https://admin.rovo.test/img-1');
    expect(auth.calls).not.toContain('refresh');
    await expectNoAxeViolations();

    await user.keyboard('{Escape}');
    await waitFor(() =>
      expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:https://admin.rovo.test/img-1'),
    );
  });

  it('rejects a KYC document with a reason the owner will read', async () => {
    const user = userEvent.setup();
    renderAt('/restaurants/rst_1');
    await user.click(await screen.findByRole('button', { name: 'Reject PAN card' }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: 'Reject PAN card' }));
    expect(within(dialog).getByText('This field is required.')).toBeInTheDocument();
    await user.type(
      within(dialog).getByLabelText('What should the owner fix?'),
      'Photo is blurred',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Reject PAN card' }));
    await waitFor(() =>
      expect(fake.bodies.decision).toMatchObject({
        id: 'doc_pan',
        decision: 'REJECTED',
        reason: 'Photo is blurred',
      }),
    );
    expect(await screen.findByText('Reason: Photo is blurred')).toBeInTheDocument();
  });

  it('approves after step-up and lists what is missing on KYC_INCOMPLETE', async () => {
    const user = userEvent.setup();
    fake.approveMissing = ['DOC_PAN_CARD', 'ZONE'];
    renderAt('/restaurants/rst_1');
    await user.click(await screen.findByRole('button', { name: 'Approve restaurant' }));
    const dialog = await screen.findByRole('dialog', { name: 'Approve Sri Sai Tiffins?' });
    await user.click(within(dialog).getByRole('button', { name: 'Approve restaurant' }));
    await stepUp(user);
    expect(await within(dialog).findByText('Approved PAN card')).toBeInTheDocument();
    expect(within(dialog).getByText('Delivery zone')).toBeInTheDocument();

    fake.approveMissing = undefined;
    await user.click(within(dialog).getByRole('button', { name: 'Approve restaurant' }));
    expect(await screen.findByText('Active')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Suspend' })).toBeInTheDocument();
  });

  it('sends the application back with a note', async () => {
    const user = userEvent.setup();
    renderAt('/restaurants/rst_1');
    await user.click(await screen.findByRole('button', { name: 'Request changes' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(
      within(dialog).getByLabelText('What should the owner change?'),
      'Upload a clearer FSSAI photo.',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Request changes' }));
    await waitFor(() =>
      expect(fake.bodies.requestChanges).toEqual({ reason: 'Upload a clearer FSSAI photo.' }),
    );
    expect(await screen.findByText('Changes requested')).toBeInTheDocument();
    expect(screen.getByText('Upload a clearer FSSAI photo.')).toBeInTheDocument();
  });

  it('rejects with a reason code and needs a note for Other', async () => {
    const user = userEvent.setup();
    renderAt('/restaurants/rst_1');
    await user.click(await screen.findByRole('button', { name: 'Reject application' }));
    const dialog = await screen.findByRole('dialog');
    await user.selectOptions(within(dialog).getByLabelText('Reason'), 'OTHER');
    await user.click(within(dialog).getByRole('button', { name: 'Reject application' }));
    expect(within(dialog).getByText('This field is required.')).toBeInTheDocument();
    await user.type(within(dialog).getByLabelText('Note'), 'Kitchen is in a residential flat.');
    await user.click(within(dialog).getByRole('button', { name: 'Reject application' }));
    await waitFor(() =>
      expect(fake.bodies.reject).toEqual({
        reasonCode: 'OTHER',
        note: 'Kitchen is in a residential flat.',
      }),
    );
  });

  it('hides review actions from an admin who may not review', async () => {
    auth.session = {
      ...fixtures.admin(),
      roles: [{ role: 'ADMIN_FINANCE', cityId: 'city_mbnr', restaurantId: null }],
    };
    renderAt('/restaurants/rst_1');
    expect(
      await screen.findByText('Only operations and super admins can review restaurants.'),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Approve FSSAI licence' })).not.toBeInTheDocument();
  });
});
