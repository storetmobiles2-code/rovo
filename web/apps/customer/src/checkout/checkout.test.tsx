import { beforeEach, describe, expect, it } from 'vitest';
import { expectNoAxeViolations, screen, userEvent, waitFor } from '@rovo/testing';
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
import type { Address, CreateOrderRequest, QuoteRequest } from '@rovo/api-client';
import { addToCart, cartStore } from '../cart/store';
import { order } from '../test/orders';
import { address, item, problem, quote, R1, renderAt, resetStores } from '../test/render';

const server = setupMsw();
let state: FakeAuthState;
let quotes: QuoteRequest[];
let placed: { key: string | null; body: CreateOrderRequest }[];
let respondQuote: () => Response;
let respondPlace: () => Response;
let addresses: Address[];

const QUOTE_ID = 'q_0193a000-0000-7000-8000-00000000f001';
const orderable = () =>
  quote({
    quoteId: QUOTE_ID,
    isOrderable: true,
    paymentOptions: [
      { method: 'ONLINE', available: true },
      { method: 'COD', available: true },
    ],
  });

function fillCart() {
  addToCart(
    {
      restaurantId: R1,
      restaurantName: 'Sri Sai Tiffins',
      restaurantNameI18n: {},
      city: 'mbnr',
      menuVersion: 4,
    },
    {
      itemId: item().id,
      variantId: null,
      addonIds: [],
      name: 'Idli (2 pcs)',
      nameI18n: {},
      vegType: 'VEG',
      variantName: null,
      addonNames: [],
      unitPaise: 4000,
      qty: 2,
    },
  );
}

beforeEach(() => {
  resetStores();
  quotes = [];
  placed = [];
  addresses = [address({ deliveryInstructions: 'Ring the bell twice' })];
  respondQuote = () => HttpResponse.json(orderable());
  respondPlace = () => HttpResponse.json({ order: order(), payment: null }, { status: 201 });
  state = createAuthState({ loginAs: fixtures.customer() });
  state.session = fixtures.customer();
  server.use(
    ...authHandlers(state),
    http.get(`${API}/me/addresses`, () => HttpResponse.json(addresses)),
    http.post(`${API}/cart/quote`, async ({ request }) => {
      quotes.push((await request.json()) as QuoteRequest);
      return respondQuote();
    }),
    http.post(`${API}/orders`, async ({ request }) => {
      placed.push({
        key: request.headers.get('Idempotency-Key'),
        body: (await request.json()) as CreateOrderRequest,
      });
      return respondPlace();
    }),
    http.get(`${API}/orders/:id`, () => HttpResponse.json(order())),
  );
});

describe('checkout', () => {
  it('prices the cart for cash on delivery and places the order', async () => {
    fillCart();
    const router = renderAt('/checkout');
    const place = await screen.findByTestId('checkout-place');
    await waitFor(() => expect(place).toBeEnabled());
    expect(place).toHaveTextContent('Place order · ₹114');
    expect(quotes[0]).toMatchObject({ paymentMethod: 'COD', addressId: address().id });
    expect(screen.getByTestId('checkout-payment')).toHaveTextContent('Cash on delivery');
    expect(screen.getByTestId('checkout-instructions')).toHaveValue('Ring the bell twice');
    await expectNoAxeViolations();

    await userEvent.type(screen.getByTestId('checkout-note'), 'Less spicy');
    await userEvent.click(place);
    await waitFor(() => expect(router.state.location.pathname).toBe(`/orders/${order().id}`));
    expect(placed).toHaveLength(1);
    expect(placed[0]!.key).toMatch(/^[0-9a-f-]{36}$/);
    expect(placed[0]!.body).toEqual({
      quoteId: QUOTE_ID,
      customerNote: 'Less spicy',
      deliveryInstructions: 'Ring the bell twice',
    });
    await waitFor(() => expect(cartStore.get()).toBeNull());
  });

  it('shows the new bill when prices change and places with a new key', async () => {
    fillCart();
    const changed = quote({
      ...orderable(),
      quoteId: 'q_new',
      bill: { ...orderable().bill, payable: { amountPaise: 12400, currency: 'INR' } },
    });
    respondPlace = () => problem(409, 'QUOTE_CHANGED', { quote: changed });
    renderAt('/checkout');
    const place = await screen.findByTestId('checkout-place');
    await waitFor(() => expect(place).toBeEnabled());
    await userEvent.click(place);
    expect(await screen.findByTestId('checkout-changed')).toHaveTextContent('Your bill changed');
    await waitFor(() => expect(place).toHaveTextContent('₹124'));
    expect(cartStore.get()).not.toBeNull();

    respondPlace = () => HttpResponse.json({ order: order(), payment: null }, { status: 201 });
    await userEvent.click(place);
    await waitFor(() => expect(placed).toHaveLength(2));
    expect(placed[1]!.body.quoteId).toBe('q_new');
    expect(placed[1]!.key).not.toBe(placed[0]!.key);
  });

  it('blocks a cart over the cash-on-delivery limit', async () => {
    fillCart();
    respondQuote = () =>
      HttpResponse.json(
        quote({
          ...orderable(),
          isOrderable: false,
          issues: [
            { code: 'COD_LIMIT_EXCEEDED', blocking: true, params: { limitPaise: 60000 } },
          ],
        }),
      );
    renderAt('/checkout');
    expect(await screen.findByTestId('checkout-cod-issue')).toHaveTextContent('up to ₹600');
    expect(screen.getByTestId('checkout-place')).toBeDisabled();
  });

  it('sends a customer with no saved address to add one', async () => {
    addresses = [];
    fillCart();
    renderAt('/checkout');
    expect(await screen.findByTestId('checkout-no-address')).toBeVisible();
    expect(screen.getByTestId('checkout-place')).toBeDisabled();
    expect(quotes).toHaveLength(0);
  });

  it('shows an empty cart when there is nothing to check out', async () => {
    renderAt('/checkout');
    expect(await screen.findByText('Your cart is empty')).toBeInTheDocument();
  });
});
