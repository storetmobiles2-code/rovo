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
import { addToCart, cartStore } from '../cart/store';
import {
  detail,
  DOSA_ID,
  dosa,
  item,
  menu,
  R1,
  R2,
  renderAt,
  resetStores,
  savedLocation,
} from '../test/render';

const server = setupMsw();
const IDLI = item().id;
let r: ReturnType<typeof detail>;

beforeEach(() => {
  resetStores();
  r = detail();
  server.use(
    ...authHandlers(createAuthState()),
    http.get(`${API}/public/restaurants/:id`, ({ params }) =>
      HttpResponse.json(
        params.id === R1 ? r : detail({ id: R2, name: 'Paradise Biryani', nameI18n: {} }),
      ),
    ),
    http.get(`${API}/public/restaurants/:id/menu`, () => HttpResponse.json(menu())),
  );
});

const page = `/mbnr/r/${R1}`;

describe('restaurant menu', () => {
  it('shows the licence, the GST note and adds a simple dish straight to the cart', async () => {
    savedLocation();
    renderAt(page);
    expect(await screen.findByTestId('fssai')).toHaveTextContent('13623999000123');
    expect(screen.getByTestId('gst-note')).toBeInTheDocument();
    await expectNoAxeViolations();

    await userEvent.click(await screen.findByTestId(`add-${IDLI}`));
    expect(await screen.findByTestId('cart-bar')).toHaveTextContent('View cart');
    expect(cartStore.get()?.lines).toEqual([
      expect.objectContaining({ itemId: IDLI, qty: 1, unitPaise: 4000 }),
    ]);
    expect(cartStore.get()?.menuVersion).toBe(4);

    await userEvent.click(
      within(screen.getByTestId(`menu-item-${IDLI}`)).getByRole('button', { name: 'Add one' }),
    );
    expect(cartStore.get()?.lines[0]?.qty).toBe(2);
  });

  it('keeps Add disabled until the required chutney is picked, then adds the priced line', async () => {
    renderAt(page);
    await userEvent.click(await screen.findByTestId(`add-${DOSA_ID}`));
    const sheet = await screen.findByTestId('item-sheet');
    const addBtn = screen.getByTestId('item-sheet-add');
    expect(addBtn).toBeDisabled();
    expect(within(sheet).getByTestId('addon-group-g-chutney-min')).toHaveTextContent(
      'Pick at least 1 option',
    );

    await userEvent.click(within(sheet).getByRole('radio', { name: /Family/ }));
    await userEvent.click(within(sheet).getByRole('checkbox', { name: /Tomato/ }));
    await userEvent.click(within(sheet).getByRole('checkbox', { name: /Peanut/ }));
    expect(within(sheet).getByRole('checkbox', { name: /Coconut/ })).toBeDisabled();
    expect(addBtn).toBeEnabled();
    expect(addBtn).toHaveTextContent('130');
    await expectNoAxeViolations();

    await userEvent.click(addBtn);
    await waitFor(() => expect(screen.queryByTestId('item-sheet')).not.toBeInTheDocument());
    expect(cartStore.get()?.lines[0]).toMatchObject({
      itemId: DOSA_ID,
      variantId: 'v-big',
      addonIds: ['a-peanut', 'a-tomato'],
      unitPaise: 13000,
    });
  });

  it('offers to repeat the last choice of a customised dish', async () => {
    renderAt(page);
    await userEvent.click(await screen.findByTestId(`add-${DOSA_ID}`));
    await userEvent.click(await screen.findByRole('checkbox', { name: /Coconut/ }));
    await userEvent.click(screen.getByTestId('item-sheet-add'));
    await waitFor(() => expect(screen.queryByTestId('item-sheet')).not.toBeInTheDocument());

    await userEvent.click(screen.getByTestId(`add-${DOSA_ID}`));
    await userEvent.click(await screen.findByTestId('repeat-last'));
    expect(cartStore.get()?.lines).toEqual([expect.objectContaining({ itemId: DOSA_ID, qty: 2 })]);
  });

  it('asks before replacing a cart from another restaurant', async () => {
    addToCart(
      {
        restaurantId: R2,
        restaurantName: 'Paradise Biryani',
        restaurantNameI18n: {},
        city: 'mbnr',
        menuVersion: 1,
      },
      {
        itemId: 'biryani',
        variantId: null,
        addonIds: [],
        name: 'Chicken Biryani',
        nameI18n: {},
        vegType: 'NON_VEG',
        variantName: null,
        addonNames: [],
        unitPaise: 25000,
      },
    );
    renderAt(page);
    await userEvent.click(await screen.findByTestId(`add-${IDLI}`));
    expect(
      await screen.findByText(/Your cart has items from Paradise Biryani/),
    ).toBeInTheDocument();
    expect(cartStore.get()?.restaurantId).toBe(R2);
    await userEvent.click(screen.getByTestId('replace-cart'));
    await waitFor(() => expect(cartStore.get()?.restaurantId).toBe(R1));
    expect(cartStore.get()?.lines).toEqual([expect.objectContaining({ itemId: IDLI })]);
  });

  it('lets people read the menu of a closed restaurant but not order', async () => {
    r = detail({ isOpen: false, availability: 'CLOSED', opensAt: '18:30' });
    renderAt(page);
    expect(await screen.findByTestId('restaurant-unavailable')).toHaveTextContent(/6:30/);
    expect(await screen.findByTestId(`add-${IDLI}`)).toBeDisabled();
  });

  it('marks an out-of-stock dish and opens a shared dish link', async () => {
    server.use(
      http.get(`${API}/public/restaurants/:id/menu`, () =>
        HttpResponse.json(menu([item({ isAvailable: false }), dosa()])),
      ),
    );
    renderAt(`${page}?item=${DOSA_ID}`);
    expect(await screen.findByTestId('item-sheet')).toBeInTheDocument();
    expect(
      within(screen.getByTestId(`menu-item-${IDLI}`)).getByTestId('item-out-of-stock'),
    ).toBeInTheDocument();
  });
});
