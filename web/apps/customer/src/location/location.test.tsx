import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { expectNoAxeViolations, screen, userEvent, waitFor, within } from '@rovo/testing';
import {
  API,
  authHandlers,
  createAuthState,
  http,
  HttpResponse,
  setupMsw,
} from '@rovo/testing/msw';
import { card, city, locality, problem, renderAt, resetStores } from '../test/render';
import { locationStore } from './store';

const server = setupMsw();
let checked: URLSearchParams[];
let status: string;
let joined: { key: string | null; body: unknown }[];

beforeEach(() => {
  resetStores();
  checked = [];
  status = 'SERVICEABLE';
  joined = [];
  server.use(
    http.post(`${API}/public/waitlist`, async ({ request }) => {
      joined.push({ key: request.headers.get('Idempotency-Key'), body: await request.json() });
      return HttpResponse.json({ status: 'WAITING' }, { status: 201 });
    }),
    ...authHandlers(createAuthState()),
    http.get(`${API}/public/cities`, () => HttpResponse.json([city()])),
    http.get(`${API}/public/localities`, ({ request }) => {
      const q = new URL(request.url).searchParams.get('q') ?? '';
      const all = [
        locality(),
        locality({
          id: '0193a000-0000-7000-8000-0000000000b2',
          name: 'Shanti Nagar',
          centroid: { lat: 16.74, lng: 77.99 },
        }),
      ];
      return HttpResponse.json(all.filter((l) => l.name.toLowerCase().includes(q.toLowerCase())));
    }),
    http.get(`${API}/public/serviceability`, ({ request }) => {
      checked.push(new URL(request.url).searchParams);
      return HttpResponse.json({
        status,
        cityId: city().id,
        localityGuess: { id: locality().id, name: 'New Town' },
      });
    }),
    http.get(`${API}/public/cuisines`, () => HttpResponse.json([])),
    http.get(`${API}/public/restaurants`, () =>
      HttpResponse.json({ items: [card()], nextCursor: null, zone: null }),
    ),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function stubGeolocation(impl: (ok: PositionCallback, fail: PositionErrorCallback) => void) {
  vi.stubGlobal('navigator', { ...navigator, geolocation: { getCurrentPosition: impl } });
}

describe('first open and location', () => {
  it('asks a new customer to set a location, then lists restaurants for the picked area', async () => {
    const router = renderAt('/');
    expect(await screen.findByTestId('home-first-open')).toBeInTheDocument();
    await userEvent.click(screen.getByTestId('home-set-location'));
    expect(await screen.findByTestId('location-screen')).toBeInTheDocument();
    await expectNoAxeViolations();

    await userEvent.type(screen.getByTestId('location-search'), 'shanti');
    await userEvent.click(await screen.findByRole('button', { name: /Shanti Nagar/ }));

    expect(await screen.findByTestId('restaurant-list')).toBeInTheDocument();
    expect(router.state.location.pathname).toBe('/');
    expect(checked[0]?.get('lat')).toBe('16.74');
    expect(locationStore.get()).toMatchObject({
      label: 'Shanti Nagar',
      source: 'locality',
      cityCode: 'mbnr',
    });
    expect(screen.getByTestId('home-location')).toHaveTextContent('Shanti Nagar');
  });

  it('uses a GPS fix and keeps the locality the server guessed as the label', async () => {
    stubGeolocation((ok) =>
      ok({
        coords: { latitude: 16.7371, longitude: 77.9852, accuracy: 12 },
      } as GeolocationPosition),
    );
    renderAt('/location');
    await userEvent.click(await screen.findByTestId('location-gps'));
    await waitFor(() =>
      expect(locationStore.get()).toMatchObject({ source: 'gps', label: 'New Town', lat: 16.7371 }),
    );
  });

  it('explains a refused permission and offers the area list', async () => {
    stubGeolocation((_ok, fail) => fail({ code: 1 } as GeolocationPositionError));
    renderAt('/location');
    await userEvent.click(await screen.findByTestId('location-gps'));
    expect(await screen.findByTestId('location-gps-error')).toHaveTextContent(/permission is off/i);
    expect(locationStore.get()).toBeNull();
  });

  it('does not save a pin outside the service area', async () => {
    status = 'OUTSIDE_SERVICE_AREA';
    renderAt('/location');
    await userEvent.click(await screen.findByRole('button', { name: /New Town/ }));
    expect(await screen.findByTestId('location-not-serviceable')).toHaveTextContent(
      /don't deliver here yet/i,
    );
    expect(locationStore.get()).toBeNull();
    await expectNoAxeViolations();
  });

  it('lists the areas for a guest even when the cities answer after the session check', async () => {
    let refreshed = () => {};
    const sessionChecked = new Promise<void>((resolve) => (refreshed = resolve));
    server.use(
      http.post(`${API}/auth/refresh`, () => {
        // Let the app handle the refusal first, then answer the cities request.
        setTimeout(refreshed, 200);
        return problem(401, 'SESSION_REVOKED');
      }),
      http.get(`${API}/public/cities`, async () => {
        await sessionChecked;
        return HttpResponse.json([city()]);
      }),
    );
    renderAt('/location');
    expect(await screen.findByRole('button', { name: /New Town/ })).toBeInTheDocument();
  });

  it('offers a retry when the cities do not load', async () => {
    let fail = true;
    server.use(
      http.get(`${API}/public/cities`, () =>
        fail ? problem(500, 'INTERNAL') : HttpResponse.json([city()]),
      ),
    );
    renderAt('/location');
    const retry = await screen.findByRole('button', { name: /try again|retry/i });
    fail = false;
    await userEvent.click(retry);
    expect(await screen.findByRole('button', { name: /New Town/ })).toBeInTheDocument();
  });

  it('lets a guest join the waitlist for an area we do not serve', async () => {
    status = 'OUTSIDE_SERVICE_AREA';
    renderAt('/location');
    await userEvent.click(await screen.findByRole('button', { name: /New Town/ }));
    const form = await screen.findByTestId('waitlist-form');
    await userEvent.type(within(form).getByLabelText('Your phone number'), '9876543210');
    await userEvent.click(within(form).getByRole('button', { name: 'Notify me' }));
    // Nothing is sent until the consent box is ticked.
    expect(await within(form).findByRole('alert')).toHaveTextContent(/tick the box/i);
    expect(joined).toHaveLength(0);
    await userEvent.click(within(form).getByRole('checkbox'));
    await userEvent.click(within(form).getByRole('button', { name: 'Notify me' }));
    expect(await screen.findByTestId('waitlist-joined')).toBeVisible();
    expect(joined).toHaveLength(1);
    expect(joined[0]!.key).toMatch(/^[0-9a-f-]{36}$/);
    expect(joined[0]!.body).toMatchObject({
      location: { lat: 16.737, lng: 77.985 },
      phone: '+919876543210',
      localityId: locality().id,
      noticeVersion: expect.stringMatching(/^waitlist-/),
    });
    expect(locationStore.get()).toBeNull();
    await expectNoAxeViolations();
  });

  it('switches the language from the location screen', async () => {
    renderAt('/location');
    await userEvent.click(await screen.findByRole('button', { name: 'తెలుగు' }));
    expect(await screen.findByRole('heading', { name: 'మీ భాష ఎంచుకోండి' })).toBeInTheDocument();
  });
});
