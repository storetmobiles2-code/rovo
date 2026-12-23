import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  type AdminDelivery,
  type ApiError,
  type DeliveryStatus,
  idempotencyHeaders,
  qk,
  type RiderDocument,
  type RiderProfile,
  type RiderStatus,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';

export const RIDER_STATUSES: readonly RiderStatus[] = [
  'APPLIED',
  'UNDER_REVIEW',
  'CHANGES_REQUESTED',
  'ACTIVE',
  'SUSPENDED',
  'REJECTED',
  'OFFBOARDED',
];

export type RiderState = NonNullable<RiderProfile['availability']>['state'];

export interface RiderFilter {
  status?: RiderStatus;
  state?: RiderState;
  q?: string;
}

/** Delivery partners, newest first; filters match GET /admin/riders. */
export function useRiderList(filter: RiderFilter) {
  const { api } = useApiClient();
  return useQuery<{ items: RiderProfile[] }, ApiError>({
    queryKey: qk.admin.list('riders', { ...filter }),
    queryFn: () =>
      unwrap(
        api.GET('/admin/riders', {
          params: {
            query: { status: filter.status, state: filter.state, q: filter.q || undefined },
          },
        }),
      ),
  });
}

export function useAdminRider(id: string) {
  const { api } = useApiClient();
  return useQuery<RiderProfile, ApiError>({
    queryKey: qk.admin.detail('riders', id),
    queryFn: () => unwrap(api.GET('/admin/riders/{id}', { params: { path: { id } } })),
  });
}

export type RiderAction =
  | { kind: 'approve' }
  | { kind: 'reject'; reason: string }
  | { kind: 'changes'; reason: string }
  | { kind: 'suspend'; reasonCode: string; note: string | null }
  | { kind: 'reinstate'; reason: string }
  | { kind: 'cash'; direction: 'INCREASE' | 'DECREASE'; amountPaise: number; reason: string };

type Wrap = <T>(fn: () => Promise<T>) => Promise<T>;

/** Review and cash actions on one partner; `wrap` adds the step-up retry. */
export function useRiderAction(id: string, wrap: Wrap) {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<RiderProfile, unknown, { action: RiderAction; key: string }>({
    mutationFn: ({ action, key }) => {
      const params = { path: { id }, header: idempotencyHeaders(key) };
      switch (action.kind) {
        case 'approve':
          return wrap(() => unwrap(api.POST('/admin/riders/{id}/approve', { params })));
        case 'reject':
          return unwrap(
            api.POST('/admin/riders/{id}/reject', { params, body: { reason: action.reason } }),
          );
        case 'changes':
          return unwrap(
            api.POST('/admin/riders/{id}/request-changes', {
              params: { path: { id } },
              body: { reason: action.reason },
            }),
          );
        case 'suspend':
          return wrap(() =>
            unwrap(
              api.POST('/admin/riders/{id}/suspend', {
                params,
                body: { reasonCode: action.reasonCode, note: action.note },
              }),
            ),
          );
        case 'reinstate':
          return wrap(() =>
            unwrap(
              api.POST('/admin/riders/{id}/reinstate', {
                params,
                body: { reason: action.reason },
              }),
            ),
          );
        case 'cash':
          // The API may later answer 202 with an approval (maker-checker); today it applies at once.
          return unwrap(
            api.POST('/admin/riders/{id}/cash-adjustments', {
              params,
              body: {
                direction: action.direction,
                amount: { amountPaise: action.amountPaise, currency: 'INR' },
                reason: action.reason,
              },
            }),
          ) as Promise<RiderProfile>;
      }
    },
    onSuccess: (rider) => {
      queryClient.setQueryData(qk.admin.detail('riders', id), rider);
      void queryClient.invalidateQueries({ queryKey: ['admin', 'riders', 'list'] });
    },
  });
}

/** Approves or rejects one of a partner's documents and updates it on the rider in place. */
export function useRiderDocDecision(riderId: string) {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<
    RiderDocument,
    ApiError,
    { docId: string; decision: 'APPROVED' | 'REJECTED'; reason?: string }
  >({
    mutationFn: ({ docId, decision, reason }) =>
      unwrap(
        api.POST('/admin/rider-documents/{id}/decision', {
          params: { path: { id: docId } },
          body: { decision, reason: reason ?? null },
        }),
      ),
    // The requirement badges are worked out on the server, so fetch the rider again.
    onSuccess: () =>
      void queryClient.invalidateQueries({ queryKey: qk.admin.detail('riders', riderId) }),
  });
}

/**
 * Fetches a document photo as a blob (the API streams it from private storage and audits the
 * view). The caller turns it into an object URL, which the admin CSP allows (`img-src blob:`).
 */
export function useRiderDocImage(wrap: Wrap) {
  const { api } = useApiClient();
  return useMutation<Blob, unknown, string>({
    mutationFn: (docId) =>
      wrap(
        () =>
          unwrap(
            api.GET('/admin/rider-documents/{id}/view', {
              params: { path: { id: docId } },
              parseAs: 'blob',
            }),
          ) as Promise<Blob>,
      ),
  });
}

/** Open deliveries (unassigned first in age order) for the dispatch board. */
export function useDeliveryList(status?: DeliveryStatus) {
  const { api } = useApiClient();
  return useQuery<{ items: AdminDelivery[] }, ApiError>({
    queryKey: qk.admin.list('deliveries', { status }),
    queryFn: () => unwrap(api.GET('/admin/deliveries', { params: { query: { status } } })),
    refetchInterval: 15_000,
  });
}

function useDeliveryStore() {
  const queryClient = useQueryClient();
  return () => {
    void queryClient.invalidateQueries({ queryKey: ['admin', 'deliveries', 'list'] });
    void queryClient.invalidateQueries({ queryKey: ['admin', 'riders', 'list'] });
  };
}

export function useAssignDelivery() {
  const { api } = useApiClient();
  const refresh = useDeliveryStore();
  return useMutation<
    AdminDelivery,
    ApiError,
    { deliveryId: string; riderId: string; reason: string; override: boolean; key: string }
  >({
    mutationFn: ({ deliveryId, riderId, reason, override, key }) =>
      unwrap(
        api.POST('/admin/deliveries/{deliveryId}/assign', {
          params: { path: { deliveryId }, header: idempotencyHeaders(key) },
          body: { riderId, reason, ...(override ? { overrideCashLimit: true } : {}) },
        }),
      ),
    onSuccess: refresh,
  });
}

export function useUnassignDelivery() {
  const { api } = useApiClient();
  const refresh = useDeliveryStore();
  return useMutation<
    AdminDelivery,
    ApiError,
    { deliveryId: string; reason: string; riderOffline: boolean; key: string }
  >({
    mutationFn: ({ deliveryId, reason, riderOffline, key }) =>
      unwrap(
        api.POST('/admin/deliveries/{deliveryId}/unassign', {
          params: { path: { deliveryId }, header: idempotencyHeaders(key) },
          body: { reason, ...(riderOffline ? { riderOffline: true } : {}) },
        }),
      ),
    onSuccess: refresh,
  });
}
