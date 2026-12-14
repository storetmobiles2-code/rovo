import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  type ApiError,
  type ApplicationCreated,
  type ApplicationInput,
  type ApplicationPatch,
  type City,
  type Cuisine,
  ifMatch,
  type KycDocType,
  type KycDocument,
  type Locality,
  type PartnerRestaurant,
  qk,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { readRuntimeConfig } from '@rovo/shell';

/** Every outlet and application the signed-in member belongs to (any status). */
export function useMyRestaurants() {
  const { api } = useApiClient();
  return useQuery<PartnerRestaurant[], ApiError>({
    queryKey: qk.partner.restaurants(),
    queryFn: () => unwrap(api.GET('/partner/restaurants')),
  });
}

/** One application or outlet as its member sees it (works from DRAFT to ACTIVE). */
export function useApplication(id: string) {
  const { api } = useApiClient();
  return useQuery<PartnerRestaurant, ApiError>({
    queryKey: qk.partner.restaurant(id),
    queryFn: () =>
      unwrap(
        api.GET('/partner/restaurants/{restaurantId}', { params: { path: { restaurantId: id } } }),
      ),
  });
}

export function useDocuments(id: string) {
  const { api } = useApiClient();
  return useQuery<KycDocument[], ApiError>({
    queryKey: qk.partner.documents(id),
    queryFn: async () =>
      (
        await unwrap(
          api.GET('/partner/restaurant-applications/{restaurantId}/documents', {
            params: { path: { restaurantId: id } },
          }),
        )
      ).items,
  });
}

function useStore() {
  const queryClient = useQueryClient();
  return (r: PartnerRestaurant) => {
    queryClient.setQueryData(qk.partner.restaurant(r.id), r);
    void queryClient.invalidateQueries({ queryKey: qk.partner.restaurants(), exact: true });
  };
}

export function useCreateApplication() {
  const { api } = useApiClient();
  const store = useStore();
  return useMutation<ApplicationCreated, ApiError, ApplicationInput>({
    mutationFn: (body) => unwrap(api.POST('/partner/restaurant-applications', { body })),
    onSuccess: (created) => store(created.restaurant),
  });
}

export function useUpdateApplication(id: string) {
  const { api } = useApiClient();
  const store = useStore();
  return useMutation<PartnerRestaurant, ApiError, { version: number; patch: ApplicationPatch }>({
    mutationFn: ({ version, patch }) =>
      unwrap(
        api.PATCH('/partner/restaurant-applications/{restaurantId}', {
          params: { path: { restaurantId: id }, header: { 'If-Match': ifMatch(version) } },
          body: patch,
        }),
      ),
    onSuccess: store,
  });
}

// --- City data for the form ---------------------------------------------------------------

/** The city new outlets apply in: the deploy's default city, else the first live one. */
export function useApplyCity(cityId?: string) {
  const { api } = useApiClient();
  return useQuery<City[], ApiError, City | undefined>({
    queryKey: qk.geo.cities(),
    queryFn: () => unwrap(api.GET('/public/cities')),
    staleTime: 60 * 60_000,
    select: (cities) =>
      cities.find((c) => c.id === cityId) ??
      cities.find((c) => c.code === readRuntimeConfig().cityDefault) ??
      cities.find((c) => c.status === 'LIVE') ??
      cities[0],
  });
}

export function useLocalities(cityId: string | undefined) {
  const { api } = useApiClient();
  return useQuery<Locality[], ApiError>({
    queryKey: qk.geo.localities(cityId ?? ''),
    queryFn: () => unwrap(api.GET('/public/localities', { params: { query: { cityId } } })),
    enabled: !!cityId,
    staleTime: 60 * 60_000,
  });
}

export function useCuisines(cityId: string | undefined) {
  const { api } = useApiClient();
  return useQuery<Cuisine[], ApiError>({
    queryKey: qk.geo.cuisines(cityId ?? ''),
    queryFn: () => unwrap(api.GET('/public/cuisines', { params: { query: { cityId } } })),
    enabled: !!cityId,
    staleTime: 60 * 60_000,
  });
}

// --- Status rules ---------------------------------------------------------------------------

/** The owner may edit details and documents only while the application is with them. */
export function isEditable(status: PartnerRestaurant['status']): boolean {
  return status === 'DRAFT' || status === 'CHANGES_REQUESTED';
}

/** KYC documents an application needs before it can be submitted (backend `requiredKYCDocs`). */
export const REQUIRED_DOCS = [
  'FSSAI_LICENSE',
  'PAN_CARD',
  'BANK_PROOF',
  'OUTLET_PHOTO',
] as const satisfies readonly KycDocType[];
/** Optional documents offered on the documents step. */
export const OPTIONAL_DOCS = ['GST_CERTIFICATE'] as const satisfies readonly KycDocType[];

/** Whether the application's own fields cover what submit checks (FSSAI number, date, cuisines). */
export function detailsComplete(r: PartnerRestaurant, today: string): boolean {
  return (
    !!r.fssaiLicenseNo &&
    !!r.fssaiValidUntil &&
    r.fssaiValidUntil > today &&
    r.cuisineCodes.length > 0
  );
}

/** Whether every required document is on file and not rejected. */
export function documentsComplete(docs: readonly KycDocument[]): boolean {
  return REQUIRED_DOCS.every((type) =>
    docs.some((d) => d.docType === type && (d.status === 'PENDING' || d.status === 'APPROVED')),
  );
}
