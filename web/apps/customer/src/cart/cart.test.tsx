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
import type { QuoteRequest } from '@rovo/api-client';
import type { Address } from '@rovo/api-client';
import {
  ADDR_HOME,
  ADDR_WORK,
  address,
  city,
  item,
  locality,
  problem,
  quote,
  R1,
  renderAt,
  resetStores,
  savedLocation,
} from '../test/render';
import { pickedAddressStore } from '../addresses/store';
import { addToCart, cartStore } from './store';

const server = setupMsw();
let state: FakeAuthState;
let bodies: QuoteRequest[];
let respond: () => Response;
let addresses: Address[];
const IDLI = item().id;

function fillCart(qty = 2, unitPaise = 4000) {
  addToCart(
    {
      restaurantId: R1,
      restaurantName: 'Sri Sai Tiffins',
      restaurantNameI18n: {},
      city: 'mbnr',
      menuVersion: 4,
    },
    {
      itemId: IDLI,
      variantId: null,
      addonIds: [],
      name: 'Idli (2 pcs)',
      nameI18n: {},
      vegType: 'VEG',
      variantName: null,
      addonNames: [],
      unitPaise,
    },
  );
  if (qty > 1) {
    const key = cartStore.get()!.lines[0]!.key;
    cartStore.set((c) =>
      c ? { ...c, lines: c.lines.map((l) => (l.key === key ? { ...l, qty } : l)) } : c,
    );
  }
}

beforeEach(() => {
  resetStores();
  bodies = [];
  respond = () => HttpResponse.json(quote());
  addresses = [];
  state = createAuthState({ loginAs: fixtures.customer() });
  server.use(
    ...authHandlers(state),
    http.get(`${API}/me/addresses`, () => HttpResponse.json(addresses)),
    http.post(`${API}/cart/quote`, async ({ request }) => {
      bodies.push((await request.json()) as QuoteRequest);
      return respond();
    }),
  );
});

describe('cart delivery address', () => {
  it('prices a signed-in cart for the picked saved address', async () => {
    state.session = fixtures.customer();
    addresses = [address(), address({ id: ADDR_WORK, label: 'WORK', isDefault: false })];
    pickedAddressStore.set(ADDR_WORK);
    savedLocation();
    fillCart();
    renderAt('/cart');
    expect(await screen.findByTestId('cart-address')).toHaveTextContent('Deliver to Work');
    await screen.findByText('Item total');
    expect(bodies).toHaveLength(1);
    expect(bodies[0]).toMatchObject({ addressId: ADDR_WORK });
    expect(bodies[0]).not.toHaveProperty('location');
    await expectNoAxeViolations();
  });

  it('falls back to the default address when the picked one is gone', async () => {
    state.session = fixtures.customer();
    addresses = [address()];
    pickedAddressStore.set(ADDR_WORK);
    savedLocation();
    fillCart();
    renderAt('/cart');
    await screen.findByText('Item total');
    expect(bodies[0]).toMatchObject({ addressId: ADDR_HOME });
  });

  it('asks a signed-in customer with no saved address to add one', async () => {
    state.session = fixtures.customer();
    savedLocation();
    fillCart();
    // The new-address form this ends on looks up the area around the pin.
    server.use(
      http.get(`${API}/public/cities`, () => HttpResponse.json([city()])),
      http.get(`${API}/public/localities`, () => HttpResponse.json([locality()])),
      http.get(`${API}/public/serviceability`, () => HttpResponse.json({ status: 'SERVICEABLE' })),
    );
    const router = renderAt('/cart');
    expect(await screen.findByTestId('cart-add-address')).toBeVisible();
    await screen.findByText('Item total');
    expect(bodies[0]).toMatchObject({ location: { lat: 16.737, lng: 77.985 } });
    await waitFor(() =>
      expect(screen.getByTestId('cart-continue')).toHaveTextContent('Add delivery address'),
    );
    await userEvent.click(screen.getByTestId('cart-continue'));
    await waitFor(() => expect(router.state.location.pathname).toBe('/account/addresses/new'));
    expect(router.state.location.search).toMatchObject({ redirect: '/cart' });
  });
});

describe('cart', () => {
  it('shows an empty cart with a way back to restaurants', async () => {
    renderAt('/cart');
    expect(await screen.findByText('Your cart is empty')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Browse restaurants' })).toBeInTheDocument();
  });

  it('asks the server for the bill with the cart lines and the delivery pin', async () => {
    savedLocation();
    fillCart();
    renderAt('/cart');
    expect(await screen.findByText('Item total')).toBeInTheDocument();
    expect(bodies[0]).toMatchObject({
      restaurantId: R1,
      lines: [{ menuItemId: IDLI, quantity: 2 }],
      location: { lat: 16.737, lng: 77.985 },
      paymentMethod: 'ONLINE',
    });
    expect(screen.getByTestId('cart-continue')).toHaveTextContent('Log in to continue');
    await expectNoAxeViolations();
  });

  it('sends a guest to log in and back to the cart', async () => {
    savedLocation();
    fillCart();
    const router = renderAt('/cart');
    await screen.findByText('Item total');
    await waitFor(() => expect(screen.getByTestId('cart-continue')).toBeEnabled());
    await userEvent.click(screen.getByTestId('cart-continue'));
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'));
    expect(router.state.location.search).toMatchObject({ redirect: '/cart' });
  });

  it('sends a signed-in customer on to checkout', async () => {
    state.session = fixtures.customer();
    addresses = [address()];
    savedLocation();
    fillCart();
    const router = renderAt('/cart');
    await waitFor(() =>
      expect(screen.getByTestId('cart-continue')).toHaveTextContent('Continue to checkout'),
    );
    await waitFor(() => expect(screen.getByTestId('cart-continue')).toBeEnabled());
    await userEvent.click(screen.getByTestId('cart-continue'));
    await waitFor(() => expect(router.state.location.pathname).toBe('/checkout'));
  });

  it('keeps the cart when the restaurant has closed and blocks checkout', async () => {
    respond = () => problem(422, 'RESTAURANT_CLOSED', { opensAt: '18:30' });
    savedLocation();
    fillCart();
    renderAt('/cart');
    const blocked = await screen.findByTestId('cart-blocked');
    expect(blocked).toHaveTextContent(/6:30/);
    expect(blocked).toHaveTextContent(/cart is saved/);
    expect(screen.getByTestId('cart-continue')).toBeDisabled();
    expect(cartStore.get()?.lines).toHaveLength(1);
  });

  it('marks a dish that is no longer available and lets it be removed', async () => {
    respond = () =>
      HttpResponse.json(
        quote({
          lines: [{ ...quote().lines[0]!, available: false }],
          issues: [{ code: 'ITEM_UNAVAILABLE', blocking: true, lineNo: 1 }],
        }),
      );
    savedLocation();
    fillCart();
    renderAt('/cart');
    expect(await screen.findByTestId('cart-line-unavailable')).toBeInTheDocument();
    expect(screen.getByTestId('cart-continue')).toBeDisabled();
    // The first session check can re-render the bill, so find the button again on each try.
    await waitFor(async () => {
      await userEvent.click(
        within(screen.getByTestId(`cart-line-${IDLI}`)).getByRole('button', { name: 'Remove' }),
      );
      expect(cartStore.get()).toBeNull();
    });
  });

  it('shows a price change and accepts it', async () => {
    savedLocation();
    fillCart(2, 3500);
    renderAt('/cart');
    expect(await screen.findByTestId('cart-changed')).toBeInTheDocument();
    expect(screen.getByTestId('cart-line-price-changed')).toHaveTextContent('35');
    await waitFor(async () => {
      await userEvent.click(screen.getByRole('button', { name: 'OK, got it' }));
      expect(cartStore.get()?.lines[0]?.unitPaise).toBe(4000);
    });
    await waitFor(() => expect(screen.queryByTestId('cart-changed')).not.toBeInTheDocument());
  });

  it('nudges toward skipping the small cart fee', async () => {
    respond = () =>
      HttpResponse.json(
        quote({
          issues: [
            {
              code: 'SMALL_CART_FEE_APPLIES',
              blocking: false,
              params: { addMorePaise: 2000, feePaise: 1500 },
            },
          ],
        }),
      );
    savedLocation();
    fillCart();
    renderAt('/cart');
    const nudge = await screen.findByTestId('small-cart-nudge');
    expect(nudge).toHaveTextContent(/Add\s*₹20\s*more to skip the\s*₹15\s*small cart fee/);
  });

  it('asks for a location before it can show the bill', async () => {
    fillCart();
    renderAt('/cart');
    expect(await screen.findByTestId('cart-needs-location')).toBeInTheDocument();
    expect(bodies).toHaveLength(0);
  });
});
