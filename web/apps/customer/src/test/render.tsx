import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router';
import type {
  Address,
  City,
  Locality,
  MenuItem,
  PublicMenu,
  Quote,
  RestaurantCard,
  RestaurantDetail,
} from '@rovo/api-client';
import { createApiClient } from '@rovo/api-client';
import { ApiClientProvider } from '@rovo/api-client/react';
import { SessionProvider } from '@rovo/auth';
import { configure, render } from '@rovo/testing';
import { HttpResponse } from '@rovo/testing/msw';
import { pickedAddressStore } from '../addresses/store';
import { cartStore } from '../cart/store';
import { type DeliveryLocation, locationStore } from '../location/store';
import { createAppRouter } from '../router';

// Screens load as lazy chunks, so give async queries more room on a busy CI runner.
configure({ asyncUtilTimeout: 3000 });

/** Renders the whole app at `path` with fresh query and API clients. */
export function renderAt(path: string) {
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }));
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const client = createApiClient({ app: 'customer', version: '0.0.0-test' });
  render(
    <QueryClientProvider client={queryClient}>
      <ApiClientProvider client={client}>
        <SessionProvider>
          <RouterProvider router={router} />
        </SessionProvider>
      </ApiClientProvider>
    </QueryClientProvider>,
  );
  return router;
}

/** The module stores cache in memory, so tests reset them as well as localStorage. */
export function resetStores() {
  cartStore.reset();
  locationStore.reset();
  pickedAddressStore.reset();
}

export const problem = (status: number, code: string, extra: Record<string, unknown> = {}) =>
  HttpResponse.json(
    {
      type: `/problems/${code.toLowerCase()}`,
      title: code,
      status,
      code,
      traceId: 'trace-test',
      ...extra,
    },
    { status, headers: { 'Content-Type': 'application/problem+json' } },
  );

export const inr = (amountPaise: number) => ({ amountPaise, currency: 'INR' as const });

export const CITY_ID = '0193a000-0000-7000-8000-000000000001';
export const R1 = '0193a000-0000-7000-8000-0000000000a1';
export const R2 = '0193a000-0000-7000-8000-0000000000a2';

export const city = (): City => ({
  id: CITY_ID,
  code: 'MBNR',
  name: 'Mahabubnagar',
  nameI18n: { te: 'మహబూబ్‌నగర్' },
  status: 'LIVE',
  centroid: { lat: 16.7488, lng: 78.0035 },
});

export const locality = (over: Partial<Locality> = {}): Locality => ({
  id: '0193a000-0000-7000-8000-0000000000b1',
  name: 'New Town',
  nameI18n: { te: 'న్యూ టౌన్' },
  pinCodes: ['509001'],
  centroid: { lat: 16.737, lng: 77.985 },
  ...over,
});

export function savedLocation(over: Partial<DeliveryLocation> = {}): DeliveryLocation {
  const loc: DeliveryLocation = {
    lat: 16.737,
    lng: 77.985,
    label: 'New Town',
    source: 'locality',
    cityId: CITY_ID,
    cityCode: 'mbnr',
    localityId: locality().id,
    status: 'SERVICEABLE',
    savedAt: Date.now(),
    ...over,
  };
  locationStore.set(loc);
  return loc;
}

export const ADDR_HOME = '0193a000-0000-7000-8000-0000000000d1';
export const ADDR_WORK = '0193a000-0000-7000-8000-0000000000d2';
export const address = (over: Partial<Address> = {}): Address => ({
  id: ADDR_HOME,
  label: 'HOME',
  labelCustom: null,
  houseNo: '4-1-12',
  buildingStreet: null,
  localityId: locality().id,
  areaText: null,
  landmark: 'Near Hanuman temple',
  cityName: 'Mahabubnagar',
  stateName: 'Telangana',
  pinCode: '509001',
  location: { lat: 16.737, lng: 77.985 },
  contactName: null,
  contactPhone: null,
  deliveryInstructions: null,
  isDefault: true,
  ...over,
});

export const card = (over: Partial<RestaurantCard> = {}): RestaurantCard => ({
  id: R1,
  name: 'Sri Sai Tiffins',
  nameI18n: { te: 'శ్రీ సాయి టిఫిన్స్' },
  image: null,
  cuisines: ['South Indian'],
  dietType: 'PURE_VEG',
  rating: { avg: 4.4, count: 120 },
  costForTwo: inr(20000),
  eta: { minMinutes: 25, maxMinutes: 35 },
  deliveryFee: inr(3000),
  distanceM: 2100,
  isOpen: true,
  opensAt: null,
  availability: 'OPEN',
  offerBadge: null,
  ...over,
});

export const detail = (over: Partial<RestaurantDetail> = {}): RestaurantDetail => ({
  ...card(),
  description: null,
  fssaiLicenseNo: '13623999000123',
  addressLine: 'Shop 4, Main Road',
  landmark: null,
  pinCode: '509001',
  location: { lat: 16.74, lng: 77.99 },
  logo: null,
  cover: null,
  hours: [],
  ...over,
});

export const item = (over: Partial<MenuItem> = {}): MenuItem => ({
  id: '0193a000-0000-7000-8000-0000000000c1',
  name: 'Idli (2 pcs)',
  nameI18n: { te: 'ఇడ్లీ (2)' },
  vegType: 'VEG',
  price: inr(4000),
  packaging: inr(0),
  isAvailable: true,
  isRecommended: false,
  description: null,
  variants: [],
  addonGroups: [],
  ...over,
});

export const DOSA_ID = '0193a000-0000-7000-8000-0000000000c2';
export const dosa = (): MenuItem =>
  item({
    id: DOSA_ID,
    name: 'Masala Dosa',
    nameI18n: { te: 'మసాలా దోశ' },
    price: inr(6000),
    variants: [
      { id: 'v-reg', name: 'Regular', price: inr(6000), isDefault: true, isAvailable: true },
      { id: 'v-big', name: 'Family', price: inr(11000), isAvailable: true },
    ],
    addonGroups: [
      {
        id: 'g-chutney',
        name: 'Chutney',
        minSelect: 1,
        maxSelect: 2,
        addons: [
          { id: 'a-coconut', name: 'Coconut', price: inr(0), vegType: 'VEG', isAvailable: true },
          { id: 'a-tomato', name: 'Tomato', price: inr(1000), vegType: 'VEG', isAvailable: true },
          { id: 'a-peanut', name: 'Peanut', price: inr(1000), vegType: 'VEG', isAvailable: true },
        ],
      },
    ],
  });

export const menu = (items: MenuItem[] = [item(), dosa()]): PublicMenu => ({
  menuVersion: 4,
  categories: [
    {
      id: '0193a000-0000-7000-8000-0000000000d1',
      name: 'Tiffins',
      nameI18n: { te: 'టిఫిన్లు' },
      items,
    },
  ],
});

export function quote(over: Partial<Quote> = {}): Quote {
  return {
    quoteId: null,
    expiresAt: '2026-12-15T10:10:00Z',
    isOrderable: false,
    restaurantId: R1,
    menuVersion: 4,
    lines: [
      {
        lineNo: 1,
        menuItemId: item().id,
        variantId: null,
        name: 'Idli (2 pcs)',
        vegType: 'VEG',
        quantity: 2,
        unitPrice: inr(4000),
        lineTotal: inr(8000),
        available: true,
        addons: [],
      },
    ],
    bill: {
      lines: [
        { component: 'ITEM_TOTAL', label: 'Item total', amount: inr(8000), isIncluded: false },
        { component: 'DELIVERY_FEE', label: 'Delivery fee', amount: inr(3000), isIncluded: false },
        { component: 'TAX', label: 'GST', amount: inr(400), isIncluded: false },
        { component: 'ROUND_OFF', label: 'Round off', amount: inr(0), isIncluded: false },
      ],
      payable: inr(11400),
    },
    distanceM: 2100,
    eta: { minMinutes: 25, maxMinutes: 35 },
    coupon: null,
    paymentOptions: [{ method: 'ONLINE', available: true }],
    issues: [],
    ...over,
  };
}
