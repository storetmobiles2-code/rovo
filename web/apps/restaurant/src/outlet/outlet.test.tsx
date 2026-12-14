import { beforeEach, describe, expect, it } from 'vitest';
import type { MenuItem, PartnerMenu, PartnerRestaurant } from '@rovo/api-client';
import { expectNoAxeViolations, screen, userEvent, waitFor, within } from '@rovo/testing';
import {
  API,
  authHandlers,
  createAuthState,
  fixtures,
  http,
  HttpResponse,
  setupMsw,
} from '@rovo/testing/msw';
import { partnerRestaurant, problem, renderAt } from '../test/render';

function item(over: Partial<MenuItem> = {}): MenuItem {
  return {
    id: 'itm_1',
    name: 'Idli (2 pcs)',
    vegType: 'VEG',
    price: { amountPaise: 4000, currency: 'INR' },
    packaging: { amountPaise: 0, currency: 'INR' },
    isAvailable: true,
    isRecommended: false,
    description: null,
    version: 2,
    ...over,
  } as MenuItem;
}

interface Fake {
  outlet: PartnerRestaurant;
  menu: PartnerMenu;
  bodies: Record<string, unknown>;
  headers: Record<string, string | null>;
}

let fake: Fake;
const server = setupMsw();

beforeEach(() => {
  fake = {
    outlet: partnerRestaurant({
      id: 'rst_1',
      status: 'ACTIVE',
      hours: [{ dayOfWeek: 1, slots: [{ opensAt: '07:00', closesAt: '11:00' }] }],
    }),
    menu: { menuVersion: 3, categories: [{ id: 'cat_1', name: 'Tiffins', items: [item()] }] },
    bodies: {},
    headers: {},
  };
  const auth = createAuthState({ session: fixtures.restaurantOwner() });
  server.use(
    ...authHandlers(auth),
    http.get(`${API}/partner/restaurants`, () => HttpResponse.json([fake.outlet])),
    http.put(`${API}/partner/restaurants/:id/operating-hours`, async ({ request }) => {
      const body = (await request.json()) as { week: { dayOfWeek: number; slots: unknown[] }[] };
      fake.bodies.hours = body;
      fake.headers.ifMatch = request.headers.get('If-Match');
      if (body.week[1]!.slots.length > 1)
        return problem(422, 'VALIDATION_FAILED', {
          fieldErrors: [{ field: 'week[1].slots', code: 'OVERLAP' }],
        });
      fake.outlet = {
        ...fake.outlet,
        hours: body.week as PartnerRestaurant['hours'],
        version: fake.outlet.version + 1,
      };
      return HttpResponse.json(fake.outlet);
    }),
    http.get(`${API}/partner/restaurants/:id/menu`, () => HttpResponse.json(fake.menu)),
    http.post(`${API}/partner/restaurants/:id/menu-categories`, async ({ request }) => {
      const body = (await request.json()) as { name: string };
      fake.menu = {
        ...fake.menu,
        categories: [...fake.menu.categories, { id: 'cat_2', name: body.name, items: [] }],
      };
      return HttpResponse.json({ id: 'cat_2', name: body.name, items: [] }, { status: 201 });
    }),
    http.post(`${API}/partner/restaurants/:id/menu-items`, async ({ request }) => {
      fake.bodies.create = await request.json();
      return HttpResponse.json(item({ id: 'itm_2' }), { status: 201 });
    }),
    http.patch(`${API}/partner/restaurants/:id/menu-items/:itemId`, async ({ request }) => {
      fake.bodies.patch = await request.json();
      fake.headers.ifMatch = request.headers.get('If-Match');
      return HttpResponse.json(item());
    }),
    http.post(
      `${API}/partner/restaurants/:id/menu-items/:itemId/availability`,
      async ({ request }) => {
        fake.bodies.availability = await request.json();
        const { isAvailable } = fake.bodies.availability as { isAvailable: boolean };
        fake.menu = {
          ...fake.menu,
          categories: fake.menu.categories.map((c) => ({
            ...c,
            items: c.items.map((i) => ({ ...i, isAvailable })),
          })),
        };
        return HttpResponse.json(item({ isAvailable }));
      },
    ),
    http.delete(`${API}/partner/restaurants/:id/menu-items/:itemId`, () => {
      fake.menu = {
        ...fake.menu,
        categories: fake.menu.categories.map((c) => ({ ...c, items: [] })),
      };
      return new HttpResponse(null, { status: 204 });
    }),
  );
});

describe('outlet hours', () => {
  it('saves the week with If-Match and shows a day error (axe)', async () => {
    const user = userEvent.setup();
    renderAt('/hours');
    const monday = await screen.findByRole('switch', { name: 'Open on Monday' });
    expect(monday).toBeChecked();
    expect(screen.getByRole('switch', { name: 'Open on Tuesday' })).not.toBeChecked();
    await expectNoAxeViolations();

    await user.click(screen.getByRole('button', { name: 'Copy Monday to all days' }));
    await user.click(screen.getByRole('button', { name: 'Save hours' }));
    await waitFor(() => expect(fake.headers.ifMatch).toBe('"v3"'));
    const week = (fake.bodies.hours as { week: { dayOfWeek: number; slots: unknown[] }[] }).week;
    expect(week).toHaveLength(7);
    expect(week[6]).toEqual({ dayOfWeek: 7, slots: [{ opensAt: '07:00', closesAt: '11:00' }] });

    const tuesday = (await screen.findByRole('switch', { name: 'Open on Tuesday' })).closest('li')!;
    await user.click(
      within(tuesday as HTMLElement).getByRole('button', { name: 'Add another time' }),
    );
    await user.click(screen.getByRole('button', { name: 'Save hours' }));
    expect(await screen.findByText(/Times on Tuesday overlap/)).toBeInTheDocument();
  });

  it('is read-only for staff', async () => {
    fake.outlet = { ...fake.outlet, myRole: 'RESTAURANT_STAFF' };
    renderAt('/hours');
    expect(await screen.findByText('Only the outlet owner can change this.')).toBeInTheDocument();
    expect(screen.getByRole('switch', { name: 'Open on Monday' })).toBeDisabled();
    expect(screen.queryByRole('button', { name: 'Save hours' })).not.toBeInTheDocument();
  });

  it('points to the application while no outlet is approved', async () => {
    fake.outlet = { ...fake.outlet, status: 'SUBMITTED' };
    renderAt('/hours');
    expect(await screen.findByText('Your outlet is not live yet')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'See your application' })).toHaveAttribute(
      'href',
      '/onboarding',
    );
  });
});

describe('outlet menu', () => {
  it('lists items by category and switches stock (axe)', async () => {
    const user = userEvent.setup();
    renderAt('/menu');
    const stock = await screen.findByRole('switch', { name: 'Idli (2 pcs) in stock' });
    expect(stock).toBeChecked();
    await expectNoAxeViolations();
    await user.click(stock);
    await waitFor(() => expect(fake.bodies.availability).toEqual({ isAvailable: false }));
    expect(await screen.findByText('Out of stock')).toBeInTheDocument();
  });

  it('adds a category', async () => {
    const user = userEvent.setup();
    renderAt('/menu');
    await user.click(await screen.findByRole('button', { name: 'Add category' }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText('Category name'), 'Dosas');
    await user.click(within(dialog).getByRole('button', { name: 'Add category' }));
    expect(await screen.findByRole('heading', { name: 'Dosas' })).toBeInTheDocument();
  });

  it('creates an item with the price in paise', async () => {
    const user = userEvent.setup();
    const router = renderAt('/menu/items/new');
    await user.type(await screen.findByLabelText('Item name'), 'Masala Dosa');
    await user.type(screen.getByLabelText('Price (₹)'), '79.50');
    await user.click(screen.getByRole('button', { name: 'Save item' }));
    await waitFor(() => expect(router.state.location.pathname).toBe('/menu'));
    expect(fake.bodies.create).toMatchObject({
      categoryId: 'cat_1',
      name: 'Masala Dosa',
      vegType: 'VEG',
      price: { amountPaise: 7950, currency: 'INR' },
      packaging: { amountPaise: 0, currency: 'INR' },
    });
  });

  it('edits an item with If-Match and rejects a bad price', async () => {
    const user = userEvent.setup();
    renderAt('/menu/items/itm_1');
    const price = await screen.findByLabelText('Price (₹)');
    expect(price).toHaveValue('40');
    await user.clear(price);
    await user.type(price, '12.345');
    await user.click(screen.getByRole('button', { name: 'Save item' }));
    expect(
      screen.getByText('Enter a price in rupees, for example 149 or 149.50.'),
    ).toBeInTheDocument();
    await user.clear(price);
    await user.type(price, '45');
    await user.click(screen.getByRole('button', { name: 'Save item' }));
    await waitFor(() => expect(fake.headers.ifMatch).toBe('"v2"'));
    expect(fake.bodies.patch).toMatchObject({ price: { amountPaise: 4500, currency: 'INR' } });
  });

  it('removes an item after confirming', async () => {
    const user = userEvent.setup();
    renderAt('/menu');
    await user.click(await screen.findByRole('button', { name: 'Remove Idli (2 pcs)' }));
    const dialog = await screen.findByRole('dialog', {
      name: 'Remove Idli (2 pcs) from the menu?',
    });
    await user.click(within(dialog).getByRole('button', { name: 'Remove Idli (2 pcs)' }));
    expect(await screen.findByText('No items yet')).toBeInTheDocument();
  });
});
