import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router';
import { beforeEach, describe, expect, it } from 'vitest';
import {
  type AdminCity,
  type AdminLocality,
  type AdminZone,
  createApiClient,
} from '@rovo/api-client';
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

const square = {
  type: 'Polygon',
  coordinates: [
    [
      [77.98, 16.73],
      [78.02, 16.73],
      [78.02, 16.77],
      [77.98, 16.77],
      [77.98, 16.73],
    ],
  ],
};

function city(over: Partial<AdminCity> = {}): AdminCity {
  return {
    id: 'city_mbnr',
    code: 'MBNR',
    slug: 'mahabubnagar',
    name: 'Mahabubnagar',
    nameI18n: { en: 'Mahabubnagar' },
    stateName: 'Telangana',
    gstStateCode: '36',
    timezone: 'Asia/Kolkata',
    status: 'PLANNED',
    centroid: { lat: 16.74, lng: 78.0 },
    launchedAt: null,
    activeZones: 1,
    localities: 1,
    hasFeeConfig: false,
    version: 2,
    ...over,
  };
}

function zone(over: Partial<AdminZone> = {}): AdminZone {
  return {
    id: 'zone_1',
    cityId: 'city_mbnr',
    code: 'MBNR-CTR',
    name: 'Town centre',
    nameI18n: { en: 'Town centre' },
    status: 'ACTIVE',
    priority: 10,
    geometry: { type: 'MultiPolygon', coordinates: [square.coordinates] },
    areaKm2: 18.5,
    vertices: 5,
    paused: false,
    pausedUntil: null,
    pauseReason: null,
    pauseMessageI18n: {},
    hasFeeConfig: true,
    activeOutlets: 3,
    version: 3,
    updatedAt: '2026-12-14T09:00:00Z',
    ...over,
  };
}

function locality(over: Partial<AdminLocality> = {}): AdminLocality {
  return {
    id: 'loc_1',
    cityId: 'city_mbnr',
    slug: 'new-town',
    name: 'New Town',
    nameI18n: { en: 'New Town' },
    searchAliases: [],
    pinCodes: ['509001'],
    centroid: { lat: 16.74, lng: 78.0 },
    isActive: true,
    version: 1,
    ...over,
  };
}

interface Fake {
  city: AdminCity;
  zones: AdminZone[];
  localities: AdminLocality[];
  steppedUp: boolean;
  liveMissing?: string[];
  requests: { method: string; path: string; body?: unknown; headers: Record<string, string> }[];
}

let auth: FakeAuthState;
let fake: Fake;
const server = setupMsw();

async function record(f: Fake, request: Request, path: string) {
  const body = request.method === 'GET' ? undefined : await request.json().catch(() => undefined);
  f.requests.push({
    method: request.method,
    path,
    body,
    headers: {
      ifMatch: request.headers.get('If-Match') ?? '',
      key: request.headers.get('Idempotency-Key') ?? '',
    },
  });
  return body as Record<string, unknown> | undefined;
}

function handlers(f: Fake) {
  return [
    http.get(`${API}/admin/cities`, () => HttpResponse.json({ items: [f.city], nextCursor: null })),
    http.patch(`${API}/admin/cities/:id`, async ({ request }) => {
      const body = await record(f, request, 'city');
      if (!f.steppedUp) return problem(401, 'STEP_UP_REQUIRED');
      if (f.liveMissing) return problem(422, 'VALIDATION_FAILED', { missing: f.liveMissing });
      f.city = { ...f.city, ...(body as Partial<AdminCity>), version: f.city.version + 1 };
      return HttpResponse.json(f.city);
    }),
    http.post(`${API}/auth/admin/step-up`, () => {
      f.steppedUp = true;
      return HttpResponse.json({ stepUpExpiresAt: new Date(Date.now() + 300_000).toISOString() });
    }),
    http.get(`${API}/admin/zones`, ({ request }) => {
      f.requests.push({
        method: 'GET',
        path: `zones?${new URL(request.url).searchParams.toString()}`,
        headers: {},
      });
      return HttpResponse.json({ items: f.zones, nextCursor: null });
    }),
    http.post(`${API}/admin/zones`, async ({ request }) => {
      const body = (await record(f, request, 'zone.create'))!;
      const z = zone({
        id: 'zone_2',
        code: String(body.code),
        name: String(body.name),
        status: 'DRAFT',
        activeOutlets: 0,
        hasFeeConfig: false,
        version: 1,
      });
      f.zones = [...f.zones, z];
      return HttpResponse.json(z, { status: 201 });
    }),
    http.put(`${API}/admin/zones/:id`, async ({ request }) => {
      const body = (await record(f, request, 'zone.update'))!;
      if (body.geometry && !body.confirmOutletImpact)
        return problem(409, 'CONFLICT', {
          outletChanges: [
            {
              restaurantId: 'rst_1',
              name: 'Sri Sai Tiffins',
              status: 'ACTIVE',
              fromZoneId: 'zone_1',
              toZoneId: 'zone_9',
            },
          ],
        });
      f.zones = f.zones.map((z) => (z.id === 'zone_1' ? { ...z, name: String(body.name) } : z));
      return HttpResponse.json(f.zones[0]);
    }),
    http.post(`${API}/admin/zones/:id/:command`, async ({ request, params }) => {
      const command = String(params.command);
      await record(f, request, `zone.${command}`);
      f.zones = f.zones.map((z) =>
        z.id === params.id
          ? {
              ...z,
              paused: command === 'pause',
              pausedUntil: command === 'pause' ? '2026-12-15T12:00:00Z' : null,
              pauseReason: command === 'pause' ? 'RAIN' : null,
            }
          : z,
      );
      return HttpResponse.json(f.zones.find((z) => z.id === params.id));
    }),
    http.get(`${API}/admin/localities`, ({ request }) => {
      const q = new URL(request.url).searchParams.get('q');
      return HttpResponse.json({
        items: q ? f.localities.filter((l) => l.name.toLowerCase().includes(q)) : f.localities,
        nextCursor: null,
      });
    }),
    http.post(`${API}/admin/localities`, async ({ request }) => {
      const body = (await record(f, request, 'locality.create'))!;
      const l = locality({ id: 'loc_2', name: String(body.name), slug: String(body.slug) });
      f.localities = [...f.localities, l];
      return HttpResponse.json(l, { status: 201 });
    }),
  ];
}

beforeEach(() => {
  auth = createAuthState({ session: fixtures.admin() });
  fake = {
    city: city(),
    zones: [zone()],
    localities: [locality()],
    steppedUp: false,
    requests: [],
  };
  server.use(...authHandlers(auth), ...handlers(fake));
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

const sent = (path: string) => fake.requests.filter((r) => r.path === path);

describe('admin cities, zones and areas', () => {
  it('shows the city, its zones and its areas (axe)', async () => {
    renderAt('/zones');
    // First test in the file: it pays the cold start, which can pass 1 s on CI.
    expect(
      await screen.findByRole('heading', { name: 'Mahabubnagar' }, { timeout: 5000 }),
    ).toBeInTheDocument();
    expect(await screen.findByText('Town centre')).toBeInTheDocument();
    expect(screen.getByText('MBNR-CTR')).toBeInTheDocument();
    expect(await screen.findByText('New Town')).toBeInTheDocument();
    expect(fake.requests[0]?.path).toBe('zones?cityId=city_mbnr');
    // An ops admin can't change the city's status.
    expect(screen.queryByLabelText('Change city status')).not.toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('adds a zone from a pasted outline and previews it', async () => {
    const user = userEvent.setup();
    renderAt('/zones');
    await user.click(await screen.findByRole('button', { name: 'New zone' }));
    const dialog = await screen.findByRole('dialog', { name: 'New zone' });
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(within(dialog).getAllByText('This is required.')).toHaveLength(2);

    await user.type(within(dialog).getByLabelText('Code'), 'mbnr-north');
    await user.type(within(dialog).getByLabelText('Name'), 'North');
    const outline = within(dialog).getByLabelText('Outline (GeoJSON)');
    await user.type(outline, 'nope');
    expect(within(dialog).getAllByText("This isn't a GeoJSON polygon.").length).toBeGreaterThan(0);
    await user.clear(outline);
    await user.click(outline);
    await user.paste(JSON.stringify(square));
    expect(within(dialog).getByRole('img', { name: 'Outline of the zone' })).toBeInTheDocument();
    await expectNoAxeViolations();

    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(sent('zone.create')).toHaveLength(1));
    const req = sent('zone.create')[0]!;
    expect(req.body).toEqual({
      cityId: 'city_mbnr',
      code: 'MBNR-NORTH',
      name: 'North',
      nameI18n: { en: 'North' },
      priority: 0,
      geometry: square,
    });
    expect(req.headers.key).not.toBe('');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(await screen.findByText('MBNR-NORTH')).toBeInTheDocument();
  });

  it('asks before a new outline moves live restaurants to another zone', async () => {
    const user = userEvent.setup();
    renderAt('/zones');
    await user.click(await screen.findByRole('button', { name: 'Edit Town centre' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit Town centre' });
    expect(within(dialog).getByLabelText('Code')).toBeDisabled();
    const outline = within(dialog).getByLabelText('Outline (GeoJSON)');
    await user.clear(outline);
    await user.click(outline);
    await user.paste(JSON.stringify(square));
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));

    expect(
      await within(dialog).findByText('1 live restaurant will move to another zone:'),
    ).toBeInTheDocument();
    expect(within(dialog).getByText('Sri Sai Tiffins: MBNR-CTR to no zone')).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Save and move them' }));

    await waitFor(() => expect(sent('zone.update')).toHaveLength(2));
    const [first, second] = sent('zone.update');
    expect(first!.headers.ifMatch).toBe('"v3"');
    expect(first!.body).not.toHaveProperty('confirmOutletImpact');
    expect(second!.body).toMatchObject({ confirmOutletImpact: true, geometry: square });
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  });

  it('saves a rename without resending the outline', async () => {
    const user = userEvent.setup();
    renderAt('/zones');
    await user.click(await screen.findByRole('button', { name: 'Edit Town centre' }));
    const dialog = await screen.findByRole('dialog');
    const name = within(dialog).getByLabelText('Name');
    await user.clear(name);
    await user.type(name, 'Old town');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(sent('zone.update')).toHaveLength(1));
    expect(sent('zone.update')[0]!.body).toEqual({
      name: 'Old town',
      nameI18n: { en: 'Old town' },
      priority: 10,
    });
  });

  it('pauses a zone with a message for customers, then resumes it', async () => {
    const user = userEvent.setup();
    renderAt('/zones');
    await user.click(await screen.findByRole('button', { name: 'Pause Town centre' }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: 'Pause' }));
    expect(within(dialog).getAllByText('This is required.')).toHaveLength(2);
    await user.selectOptions(within(dialog).getByLabelText('Reason'), 'RAIN');
    await user.selectOptions(within(dialog).getByLabelText('Pause for'), '3');
    await user.type(
      within(dialog).getByLabelText('Message to customers (English)'),
      'Deliveries are paused because of heavy rain.',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Pause' }));
    await waitFor(() => expect(sent('zone.pause')).toHaveLength(1));
    const body = sent('zone.pause')[0]!.body as { pausedUntil: string };
    expect(body).toMatchObject({
      reasonCode: 'RAIN',
      messageI18n: { en: 'Deliveries are paused because of heavy rain.' },
    });
    const hours = (Date.parse(body.pausedUntil) - Date.now()) / 3_600_000;
    expect(hours).toBeGreaterThan(2.9);
    expect(hours).toBeLessThanOrEqual(3);

    await user.click(await screen.findByRole('button', { name: 'Resume Town centre' }));
    const confirm = await screen.findByRole('dialog', {
      name: 'Resume deliveries in Town centre?',
    });
    await user.click(within(confirm).getByRole('button', { name: 'Resume' }));
    await waitFor(() => expect(sent('zone.resume')).toHaveLength(1));
  });

  it('lets a super admin take a city live after a step-up and says what is missing', async () => {
    auth.session = {
      ...fixtures.admin(),
      roles: [{ role: 'ADMIN_SUPER', cityId: null, restaurantId: null }],
    };
    fake.liveMissing = ['FEE_CONFIG'];
    const user = userEvent.setup();
    renderAt('/zones');
    await user.selectOptions(await screen.findByLabelText('Change city status'), 'LIVE');
    const dialog = await screen.findByRole('dialog', { name: 'Set Mahabubnagar to Live?' });
    await user.click(within(dialog).getByRole('button', { name: 'Change status' }));
    const form = await screen.findByTestId('step-up-form');
    await user.type(within(form).getByLabelText('Authenticator code'), '654321');
    await user.click(within(form).getByRole('button', { name: 'Confirm' }));
    expect(
      await within(dialog).findByText('Approve a delivery fee for the city or this zone.'),
    ).toBeInTheDocument();

    fake.liveMissing = undefined;
    await user.click(within(dialog).getByRole('button', { name: 'Change status' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(await screen.findByText('Live')).toBeInTheDocument();
    expect(sent('city').at(-1)!.body).toEqual({ status: 'LIVE' });
    expect(sent('city').at(-1)!.headers.ifMatch).toBe('"v2"');
  });

  it('adds an area with its PIN codes and centre point', async () => {
    const user = userEvent.setup();
    renderAt('/zones');
    await user.click(await screen.findByRole('button', { name: 'New area' }));
    const dialog = await screen.findByRole('dialog', { name: 'New area' });
    await user.type(within(dialog).getByLabelText('Name'), 'Bus Stand');
    await user.type(within(dialog).getByLabelText('Short name for links'), 'Bus-Stand');
    await user.type(within(dialog).getByLabelText('PIN codes'), '509001, 50900');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(within(dialog).getByText("This isn't in the right format.")).toBeInTheDocument();
    await user.type(within(dialog).getByLabelText('PIN codes'), '2');
    await user.type(within(dialog).getByLabelText('Other names'), 'bustand, RTC');
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(sent('locality.create')).toHaveLength(1));
    expect(sent('locality.create')[0]!.body).toEqual({
      cityId: 'city_mbnr',
      name: 'Bus Stand',
      nameI18n: { en: 'Bus Stand' },
      slug: 'bus-stand',
      pinCodes: ['509001', '509002'],
      searchAliases: ['bustand', 'RTC'],
      centroid: { lat: 16.74, lng: 78 },
      isActive: true,
    });
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(await screen.findByText('Bus Stand')).toBeInTheDocument();
  });
});
