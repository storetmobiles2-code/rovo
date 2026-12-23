import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Address, AddressInput } from '@rovo/api-client';
import { act, expectNoAxeViolations, screen, userEvent, waitFor, within } from '@rovo/testing';
import {
  API,
  authHandlers,
  createAuthState,
  fixtures,
  http,
  HttpResponse,
  setupMsw,
} from '@rovo/testing/msw';
import {
  ADDR_HOME,
  ADDR_WORK,
  address,
  city,
  locality,
  problem,
  renderAt,
  resetStores,
  savedLocation,
} from '../test/render';
import { pickedAddressStore } from './store';

// jsdom has no WebGL, so MapLibre is replaced by a small fake that keeps a centre, fires the
// events the pin-drop listens to and records what the screen asked of it.
const maps = vi.hoisted(() => {
  type Handler = (e: Record<string, unknown>) => void;
  const state = {
    noWebGL: false,
    hangTiles: false,
    last: null as null | FakeMap,
  };
  class FakeMap {
    center: { lat: number; lng: number };
    handlers: Record<string, Handler[]> = {};
    touchZoomRotate = { disableRotation: () => undefined };
    constructor(public options: { center: [number, number] }) {
      if (state.noWebGL) throw new Error('WebGL is not supported');
      this.center = { lng: options.center[0], lat: options.center[1] };
      state.last = this;
      if (!state.hangTiles) queueMicrotask(() => this.fire('load', {}));
    }
    fire(name: string, e: Record<string, unknown> = {}) {
      for (const h of this.handlers[name] ?? []) h(e);
    }
    on(name: string, h: Handler) {
      (this.handlers[name] ??= []).push(h);
      return this;
    }
    once(name: string, h: Handler) {
      return this.on(name, h);
    }
    getCenter() {
      return { ...this.center };
    }
    jumpTo({ center }: { center: [number, number] }) {
      this.center = { lng: center[0], lat: center[1] };
      this.fire('moveend', {});
    }
    panBy([x, y]: [number, number], _o: unknown, data: Record<string, unknown>) {
      // 40 px is about 0.0001 degrees at the starting zoom in this fake.
      this.center = { lat: this.center.lat - y / 400000, lng: this.center.lng + x / 400000 };
      this.fire('moveend', data);
    }
    remove() {}
  }
  return { state, FakeMap };
});
vi.mock('maplibre-gl', () => ({ Map: maps.FakeMap, addProtocol: vi.fn() }));

const server = setupMsw();
let saved: Address[];
let posted: AddressInput[];
let patched: { id: string; body: AddressInput }[];
let deleted: string[];
let createResponse: (() => Response) | null;
let area: { status: string; localityGuess?: { id: string; name: string } | null };

beforeEach(() => {
  resetStores();
  saved = [address(), address({ id: ADDR_WORK, label: 'WORK', houseNo: '12', isDefault: false })];
  posted = [];
  patched = [];
  deleted = [];
  createResponse = null;
  maps.state.noWebGL = false;
  maps.state.hangTiles = false;
  maps.state.last = null;
  area = { status: 'SERVICEABLE', localityGuess: { id: locality().id, name: 'New Town' } };
  server.use(
    http.get(`${API}/public/serviceability`, () => HttpResponse.json(area)),
    ...authHandlers(createAuthState({ session: fixtures.customer() })),
    http.get(`${API}/public/cities`, () => HttpResponse.json([city()])),
    http.get(`${API}/public/localities`, () => HttpResponse.json([locality()])),
    http.get(`${API}/me/addresses`, () => HttpResponse.json(saved)),
    http.post(`${API}/me/addresses`, async ({ request }) => {
      const body = (await request.json()) as AddressInput;
      posted.push(body);
      if (createResponse) return createResponse();
      const created = address({
        ...body,
        id: '0193a000-0000-7000-8000-0000000000d3',
        isDefault: false,
      } as Partial<Address>);
      saved = [...saved, created];
      return HttpResponse.json(
        { address: created, serviceability: { status: 'SERVICEABLE' } },
        { status: 201 },
      );
    }),
    http.patch(`${API}/me/addresses/:id`, async ({ request, params }) => {
      const body = (await request.json()) as AddressInput;
      patched.push({ id: String(params.id), body });
      return HttpResponse.json(address({ ...body, id: String(params.id) } as Partial<Address>));
    }),
    http.delete(`${API}/me/addresses/:id`, ({ params }) => {
      deleted.push(String(params.id));
      saved = saved.filter((a) => a.id !== params.id);
      return new HttpResponse(null, { status: 204 });
    }),
  );
});

afterEach(() => {
  vi.useRealTimers();
});

describe('saved addresses', () => {
  it('lists addresses and picks one for delivery, back to the cart', async () => {
    const router = renderAt('/account/addresses?redirect=/cart');
    const work = await screen.findByTestId(`address-${ADDR_WORK}`);
    expect(within(screen.getByTestId(`address-${ADDR_HOME}`)).getByText('Default')).toBeVisible();
    expect(
      within(screen.getByTestId(`address-${ADDR_HOME}`)).getByText('Delivering here'),
    ).toBeVisible();
    await expectNoAxeViolations();
    await userEvent.click(within(work).getByRole('button', { name: 'Deliver here' }));
    expect(pickedAddressStore.get()).toBe(ADDR_WORK);
    await waitFor(() => expect(router.state.location.pathname).toBe('/cart'));
  });

  it('deletes an address after confirming', async () => {
    pickedAddressStore.set(ADDR_WORK);
    renderAt('/account/addresses');
    await userEvent.click(await screen.findByRole('button', { name: 'Delete Work' }));
    await userEvent.click(await screen.findByTestId('address-delete-confirm'));
    await waitFor(() => expect(deleted).toEqual([ADDR_WORK]));
    await waitFor(() =>
      expect(screen.queryByTestId(`address-${ADDR_WORK}`)).not.toBeInTheDocument(),
    );
    expect(pickedAddressStore.get()).toBeNull();
  });

  it('saves a new address at the browsing pin', async () => {
    saved = [];
    savedLocation();
    const router = renderAt('/account/addresses/new');
    expect(await screen.findByTestId('address-pin')).toHaveTextContent('New Town');
    await userEvent.type(screen.getByLabelText('House or flat number'), '7-2-40');
    await userEvent.type(screen.getByLabelText(/^Landmark/), 'Opposite the bus stand');
    await userEvent.type(screen.getByLabelText('PIN code'), '509001');
    await expectNoAxeViolations();
    await userEvent.click(screen.getByTestId('address-save'));
    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0]).toMatchObject({
      label: 'HOME',
      houseNo: '7-2-40',
      landmark: 'Opposite the bus stand',
      pinCode: '509001',
      localityId: locality().id,
      location: { lat: 16.737, lng: 77.985 },
      buildingStreet: null,
      contactPhone: null,
    });
    await waitFor(() => expect(router.state.location.pathname).toBe('/account/addresses'));
  });

  it('asks for the house number, landmark and PIN before saving', async () => {
    savedLocation();
    renderAt('/account/addresses/new');
    await userEvent.click(await screen.findByTestId('address-save'));
    expect(await screen.findAllByText('Please fill this in.')).toHaveLength(2);
    expect(screen.getByText('Please check this.')).toBeVisible();
    expect(posted).toHaveLength(0);
  });

  it('explains a pin outside the delivery area', async () => {
    savedLocation();
    createResponse = () => problem(422, 'OUTSIDE_SERVICE_AREA');
    renderAt('/account/addresses/new');
    await userEvent.type(await screen.findByLabelText('House or flat number'), '1');
    await userEvent.type(screen.getByLabelText(/^Landmark/), 'Near the well');
    await userEvent.type(screen.getByLabelText('PIN code'), '509001');
    await userEvent.click(screen.getByTestId('address-save'));
    expect(await screen.findByTestId('address-pin-error')).toBeVisible();
  });

  it('edits a saved address and keeps its pin', async () => {
    renderAt(`/account/addresses/${ADDR_WORK}`);
    const house = await screen.findByLabelText('House or flat number');
    expect(house).toHaveValue('12');
    await userEvent.clear(house);
    await userEvent.type(house, '12A');
    await userEvent.click(screen.getByTestId('address-save'));
    await waitFor(() => expect(patched).toHaveLength(1));
    expect(patched[0]).toMatchObject({
      id: ADDR_WORK,
      body: { label: 'WORK', houseNo: '12A', location: { lat: 16.737, lng: 77.985 } },
    });
  });

  it('places the pin by moving the map, and fills the area from it', async () => {
    saved = [];
    renderAt('/account/addresses/new');
    // No browsing pin yet: the map starts at the city, and that alone is not a pin.
    await screen.findByTestId('address-map');
    await waitFor(() => expect(maps.state.last).not.toBeNull());
    expect(maps.state.last!.options).toMatchObject({ center: [78.0035, 16.7488] });
    expect(screen.getByTestId('address-pin')).toHaveTextContent(/Move the map/);
    await userEvent.click(screen.getByTestId('address-save'));
    expect(await screen.findByTestId('address-pin-error')).toBeVisible();

    // The customer drags the map: the centre becomes the pin and the area is filled in.
    act(() => {
      maps.state.last!.center.lat = 16.7401;
      maps.state.last!.center.lng = 77.9902;
      maps.state.last!.fire('moveend', { originalEvent: {} });
    });
    expect(await screen.findByTestId('address-area')).toHaveTextContent('Area: New Town');
    expect(screen.getByTestId('address-pin')).toHaveTextContent('Pin placed on the map.');
    expect(screen.queryByTestId('address-pin-error')).toBeNull();

    // The arrow buttons move it too, for anyone who can't drag.
    await userEvent.click(screen.getByRole('button', { name: 'Move the pin north' }));
    await userEvent.type(screen.getByLabelText('House or flat number'), '3');
    await userEvent.type(screen.getByLabelText(/^Landmark/), 'Behind the post office');
    await userEvent.type(screen.getByLabelText('PIN code'), '509001');
    await expectNoAxeViolations();
    await userEvent.click(screen.getByTestId('address-save'));
    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0]!.localityId).toBe(locality().id);
    expect(posted[0]!.location.lat).toBeCloseTo(16.7402, 4);
    expect(posted[0]!.location.lng).toBeCloseTo(77.9902, 4);
  });

  it('stops saving a pin we do not deliver to', async () => {
    area = { status: 'OUTSIDE_SERVICE_AREA', localityGuess: null };
    savedLocation();
    renderAt('/account/addresses/new');
    expect(await screen.findByTestId('address-area-outside')).toHaveTextContent(
      "We don't deliver to this pin yet.",
    );
    expect(screen.getByTestId('address-save')).toBeDisabled();
  });

  it('falls back to the current location when the map cannot start', async () => {
    maps.state.noWebGL = true;
    savedLocation();
    renderAt('/account/addresses/new');
    expect(await screen.findByTestId('address-map-failed')).toHaveTextContent(
      /Use your current location as the pin/,
    );
    expect(screen.getByRole('button', { name: 'Use my current location' })).toBeVisible();
  });

  it('falls back when the map tiles do not load in time', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    maps.state.hangTiles = true;
    savedLocation();
    renderAt('/account/addresses/new');
    await screen.findByTestId('address-map');
    act(() => {
      vi.advanceTimersByTime(8000);
    });
    expect(await screen.findByTestId('address-map-failed')).toBeVisible();
  });
});
