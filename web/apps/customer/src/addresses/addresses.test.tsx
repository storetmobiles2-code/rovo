import { beforeEach, describe, expect, it } from 'vitest';
import type { Address, AddressInput } from '@rovo/api-client';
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

const server = setupMsw();
let saved: Address[];
let posted: AddressInput[];
let patched: { id: string; body: AddressInput }[];
let deleted: string[];
let createResponse: (() => Response) | null;

beforeEach(() => {
  resetStores();
  saved = [address(), address({ id: ADDR_WORK, label: 'WORK', houseNo: '12', isDefault: false })];
  posted = [];
  patched = [];
  deleted = [];
  createResponse = null;
  server.use(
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
});
