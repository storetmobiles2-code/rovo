import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  type AdminRestaurant,
  type ApiError,
  idempotencyHeaders,
  type KycDocument,
  qk,
  type RestaurantStatus,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';

const PAGE = 50;

export const RESTAURANT_STATUSES: readonly RestaurantStatus[] = [
  'DRAFT',
  'SUBMITTED',
  'CHANGES_REQUESTED',
  'ACTIVE',
  'SUSPENDED',
  'REJECTED',
  'OFFBOARDED',
];

export type ListKind = 'applications' | 'all';

export interface ListFilter {
  kind: ListKind;
  status?: RestaurantStatus;
  q?: string;
}

/** The review queue (submitted by default) or every restaurant, a page at a time. */
export function useRestaurantList(filter: ListFilter) {
  const { api } = useApiClient();
  return useInfiniteQuery({
    queryKey: qk.admin.list(
      filter.kind === 'applications' ? 'restaurant-applications' : 'restaurants',
      { status: filter.status, q: filter.q },
    ),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      filter.kind === 'applications'
        ? unwrap(
            api.GET('/admin/restaurant-applications', {
              params: { query: { status: filter.status, cursor: pageParam, limit: PAGE } },
            }),
          )
        : unwrap(
            api.GET('/admin/restaurants', {
              params: {
                query: {
                  status: filter.status,
                  q: filter.q || undefined,
                  cursor: pageParam,
                  limit: PAGE,
                },
              },
            }),
          ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  });
}

export function useAdminRestaurant(id: string) {
  const { api } = useApiClient();
  return useQuery<AdminRestaurant, ApiError>({
    queryKey: qk.admin.detail('restaurants', id),
    queryFn: () => unwrap(api.GET('/admin/restaurants/{id}', { params: { path: { id } } })),
  });
}

/** Puts a fresh copy in the detail cache and marks the lists stale. */
function useStore(id: string) {
  const queryClient = useQueryClient();
  return {
    restaurant: (r: AdminRestaurant) => {
      queryClient.setQueryData<AdminRestaurant>(qk.admin.detail('restaurants', id), (prev) => ({
        ...r,
        kycDocuments: r.kycDocuments ?? prev?.kycDocuments,
      }));
      void queryClient.invalidateQueries({ queryKey: ['admin', 'restaurants', 'list'] });
      void queryClient.invalidateQueries({
        queryKey: ['admin', 'restaurant-applications', 'list'],
      });
    },
    document: (doc: KycDocument) => {
      queryClient.setQueryData<AdminRestaurant>(qk.admin.detail('restaurants', id), (prev) =>
        prev
          ? { ...prev, kycDocuments: prev.kycDocuments?.map((d) => (d.id === doc.id ? doc : d)) }
          : prev,
      );
    },
  };
}

export type RestaurantAction =
  | { kind: 'approve' }
  | { kind: 'request-changes'; reason: string }
  | { kind: 'reject'; reasonCode: string; note: string | null }
  | { kind: 'suspend'; reasonCode: string; note: string | null }
  | { kind: 'reinstate'; reason: string };

/** Review actions; `wrap` adds the step-up retry for the ones that need it. */
export function useRestaurantAction(id: string, wrap: <T>(fn: () => Promise<T>) => Promise<T>) {
  const { api } = useApiClient();
  const store = useStore(id);
  return useMutation<AdminRestaurant, unknown, { action: RestaurantAction; key: string }>({
    mutationFn: ({ action, key }) => {
      const params = { path: { id }, header: idempotencyHeaders(key) };
      switch (action.kind) {
        case 'approve':
          return wrap(() => unwrap(api.POST('/admin/restaurants/{id}/approve', { params })));
        case 'suspend':
          return wrap(() =>
            unwrap(
              api.POST('/admin/restaurants/{id}/suspend', {
                params,
                body: { reasonCode: action.reasonCode, note: action.note },
              }),
            ),
          );
        case 'reinstate':
          return wrap(() =>
            unwrap(
              api.POST('/admin/restaurants/{id}/reinstate', {
                params,
                body: { reason: action.reason },
              }),
            ),
          );
        case 'request-changes':
          return unwrap(
            api.POST('/admin/restaurants/{id}/request-changes', {
              params,
              body: { reason: action.reason },
            }),
          );
        case 'reject':
          return unwrap(
            api.POST('/admin/restaurants/{id}/reject', {
              params,
              body: { reasonCode: action.reasonCode, note: action.note },
            }),
          );
      }
    },
    onSuccess: store.restaurant,
  });
}

export function useKycDecision(restaurantId: string) {
  const { api } = useApiClient();
  const store = useStore(restaurantId);
  return useMutation<
    KycDocument,
    ApiError,
    { docId: string; decision: 'APPROVED' | 'REJECTED'; reason?: string; key: string }
  >({
    mutationFn: ({ docId, decision, reason, key }) =>
      unwrap(
        api.POST('/admin/kyc/{id}/decision', {
          params: { path: { id: docId }, header: idempotencyHeaders(key) },
          body: { decision, reason: reason ?? null },
        }),
      ),
    onSuccess: store.document,
  });
}

/**
 * Fetches a KYC image as a blob (the API streams it from private storage and audits the
 * view). The caller turns it into an object URL, which the admin CSP allows (`img-src blob:`).
 */
export function useKycImage(wrap: <T>(fn: () => Promise<T>) => Promise<T>) {
  const { api } = useApiClient();
  return useMutation<Blob, unknown, string>({
    mutationFn: (docId) =>
      wrap(
        () =>
          unwrap(
            api.GET('/admin/kyc/{id}/view', { params: { path: { id: docId } }, parseAs: 'blob' }),
          ) as Promise<Blob>,
      ),
  });
}
