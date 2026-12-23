import { beforeEach, describe, expect, it } from 'vitest';
import { expectNoAxeViolations, screen, userEvent, waitFor, within } from '@rovo/testing';
import {
  API,
  authHandlers,
  createAuthState,
  http,
  HttpResponse,
  setupMsw,
} from '@rovo/testing/msw';
import { card, dosa, R1, R2, renderAt, resetStores, savedLocation } from '../test/render';

const server = setupMsw();
let listed: URLSearchParams[];
let zone: { paused: boolean; message: string | null } | null;

beforeEach(() => {
  resetStores();
  listed = [];
  zone = null;
  server.use(
    ...authHandlers(createAuthState()),
    http.get(`${API}/public/cuisines`, () =>
      HttpResponse.json([
        { code: 'south-indian', name: 'South Indian', nameI18n: { te: 'దక్షిణ భారత' } },
        { code: 'biryani', name: 'Biryani' },
      ]),
    ),
    http.get(`${API}/public/restaurants`, ({ request }) => {
      listed.push(new URL(request.url).searchParams);
      return HttpResponse.json({
        items: [
          card(),
          card({
            id: R2,
            name: 'Paradise Biryani',
            nameI18n: {},
            dietType: 'MIXED',
            rating: { avg: 0, count: 2 },
            isOpen: false,
            opensAt: '18:30',
            availability: 'CLOSED',
          }),
        ],
        nextCursor: null,
        zone,
      });
    }),
  );
});

describe('restaurant list', () => {
  it('shows each restaurant with its time, fee and whether it is open', async () => {
    savedLocation();
    renderAt('/');
    const list = await screen.findByTestId('restaurant-list');
    const open = within(list).getByTestId(`restaurant-card-${R1}`);
    expect(open).toHaveTextContent('Sri Sai Tiffins');
    expect(open).toHaveTextContent('25–35 min');
    expect(within(open).getByTestId('card-fee')).toHaveTextContent('30');
    expect(open).toHaveTextContent('Pure veg');

    const closed = within(list).getByTestId(`restaurant-card-${R2}`);
    expect(within(closed).getByTestId('card-unavailable')).toHaveTextContent(/opens at 6:30/i);
    expect(closed).toHaveTextContent('New');
    expect(screen.getByTestId('ranking-disclosure')).toHaveAttribute('href', '/legal/ranking');
    expect(listed[0]?.get('lat')).toBe('16.737');
    await expectNoAxeViolations();
  });

  it('sends the veg and cuisine filters to the server', async () => {
    savedLocation();
    renderAt('/');
    await screen.findByTestId('restaurant-list');
    await userEvent.click(screen.getByRole('switch', { name: 'Veg only' }));
    await waitFor(() => expect(listed.at(-1)?.get('veg')).toBe('true'));
    await userEvent.click(
      within(screen.getByTestId('cuisine-chips')).getByRole('button', { name: 'Biryani' }),
    );
    await waitFor(() => expect(listed.at(-1)?.get('cuisine')).toBe('biryani'));
    expect(
      within(screen.getByTestId('cuisine-chips')).getByRole('button', { name: 'Biryani' }),
    ).toHaveAttribute('aria-pressed', 'true');
  });

  it('says when deliveries in the area are paused', async () => {
    zone = { paused: true, message: null };
    savedLocation({ status: 'ZONE_PAUSED' });
    renderAt('/');
    expect(await screen.findByTestId('zone-paused')).toHaveTextContent(/paused/i);
  });

  it('opens a restaurant from its card', async () => {
    savedLocation();
    server.use(
      http.get(`${API}/public/restaurants/:id`, () =>
        HttpResponse.json({ code: 'NOPE' }, { status: 500 }),
      ),
      http.get(`${API}/public/restaurants/:id/menu`, () =>
        HttpResponse.json({ code: 'NOPE' }, { status: 500 }),
      ),
    );
    const router = renderAt('/');
    await userEvent.click(await screen.findByRole('link', { name: /Sri Sai Tiffins/ }));
    await waitFor(() => expect(router.state.location.pathname).toBe(`/mbnr/r/${R1}`));
  });
});

describe('search', () => {
  it('finds restaurants and dishes once two letters are typed', async () => {
    savedLocation();
    const asked: string[] = [];
    server.use(
      http.get(`${API}/public/search`, ({ request }) => {
        asked.push(new URL(request.url).searchParams.get('q') ?? '');
        return HttpResponse.json({
          restaurants: [card()],
          dishes: [{ item: dosa(), restaurant: card() }],
        });
      }),
    );
    renderAt('/search');
    await userEvent.type(await screen.findByTestId('search-input'), 'do');
    const dishes = await screen.findByTestId('search-dishes');
    expect(asked).toEqual(['do']);
    const link = within(dishes).getByRole('link', { name: /Masala Dosa/ });
    expect(link.getAttribute('href')).toContain(`/mbnr/r/${R1}?item=`);
    expect(screen.getByTestId(`restaurant-card-${R1}`)).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('asks for a location before searching', async () => {
    renderAt('/search');
    expect(await screen.findByText(/Set your delivery location to search/)).toBeInTheDocument();
  });
});
