import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router';
import { createApiClient, type KycDocument, type PartnerRestaurant } from '@rovo/api-client';
import { ApiClientProvider } from '@rovo/api-client/react';
import { SessionProvider } from '@rovo/auth';
import { render } from '@rovo/testing';
import { HttpResponse } from '@rovo/testing/msw';
import { createAppRouter } from '../router';

/** Renders the whole app at `path` with fresh query and API clients. */
export function renderAt(path: string) {
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }));
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const client = createApiClient({ app: 'restaurant', version: '0.0.0-test' });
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

export function partnerRestaurant(over: Partial<PartnerRestaurant> = {}): PartnerRestaurant {
  return {
    id: 'rst_new',
    name: 'Sri Sai Tiffins',
    slug: 'sri-sai-tiffins',
    status: 'DRAFT',
    statusReason: null,
    reviewNote: null,
    myRole: 'RESTAURANT_OWNER',
    myPermissions: [],
    dietType: 'PURE_VEG',
    cuisineCodes: ['SOUTH_INDIAN'],
    description: null,
    legalName: null,
    phone: '+919876543210',
    addressLine: 'Shop 4, Main Road',
    landmark: null,
    pinCode: '509001',
    location: { lat: 16.74, lng: 77.99 },
    cityId: 'city_mbnr',
    zoneId: null,
    fssaiLicenseNo: null,
    fssaiValidUntil: null,
    minOrderPaise: 0,
    avgPrepTimeMin: 20,
    packagingMode: 'NONE',
    acceptingOrders: false,
    pausedUntil: null,
    pauseReason: null,
    menuVersion: 1,
    hours: [],
    agreementVersion: null,
    submittedAt: null,
    version: 3,
    ...over,
  } as PartnerRestaurant;
}

export function kycDocument(over: Partial<KycDocument> = {}): KycDocument {
  return {
    id: 'doc_1',
    restaurantId: 'rst_new',
    docType: 'FSSAI_LICENSE',
    fileId: 'file_1',
    docNumberLast4: null,
    validUntil: null,
    status: 'PENDING',
    rejectionReason: null,
    reviewedAt: null,
    createdAt: '2026-12-01T10:00:00Z',
    ...over,
  };
}
