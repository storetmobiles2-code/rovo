import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  type ApiError,
  idempotencyHeaders,
  isApiError,
  qk,
  type RiderApplicationInput,
  type RiderApplicationResult,
  type RiderCash,
  type RiderDelivery,
  type RiderDocuments,
  type RiderHistoryPage,
  type RiderProfile,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { newIdempotencyKey } from '@rovo/utils';
import { currentPosition } from './geo';

const meKey = () => [...qk.rider.state(), 'me'] as const;
const activeKey = () => [...qk.rider.state(), 'active'] as const;
const cashKey = () => [...qk.rider.state(), 'cash'] as const;
export const documentsKey = () => [...qk.rider.state(), 'documents'] as const;

/** The partner's own record, or null when they have not applied yet (the API answers 404). */
export function useRiderMe() {
  const { api } = useApiClient();
  return useQuery<RiderProfile | null, ApiError>({
    queryKey: meKey(),
    queryFn: async () => {
      try {
        return await unwrap(api.GET('/rider/me'));
      } catch (error) {
        if (isApiError(error) && error.status === 404) return null;
        throw error;
      }
    },
  });
}

export function useApply() {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<RiderApplicationResult, ApiError, RiderApplicationInput>({
    mutationFn: (body) => unwrap(api.POST('/rider/applications', { body })),
    onSuccess: (res) => queryClient.setQueryData(meKey(), res.rider),
  });
}

export function useSubmitApplication() {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<RiderProfile, ApiError, void>({
    mutationFn: () =>
      unwrap(
        api.POST('/rider/applications/submit', {
          params: { header: idempotencyHeaders(newIdempotencyKey()) },
        }),
      ),
    onSuccess: (rider) => queryClient.setQueryData(meKey(), rider),
  });
}

/** The applicant's documents and which required ones are still missing. */
export function useRiderDocuments(enabled = true) {
  const { api } = useApiClient();
  return useQuery<RiderDocuments, ApiError>({
    queryKey: documentsKey(),
    queryFn: () => unwrap(api.GET('/rider/documents')),
    enabled,
  });
}

/** True when every required document is on file, so the application can be sent. */
export function documentsReady(docs?: RiderDocuments): boolean {
  return (
    !!docs && docs.requirements.every((r) => r.status === 'PENDING' || r.status === 'APPROVED')
  );
}

/** Goes online or offline with a fresh GPS fix (the API needs one either way). */
export function useSetAvailability() {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<RiderProfile, unknown, 'AVAILABLE' | 'OFFLINE'>({
    mutationFn: async (state) => {
      const location = await currentPosition();
      return unwrap(
        api.PUT('/rider/availability', {
          params: { header: idempotencyHeaders(newIdempotencyKey()) },
          body: { state, location },
        }),
      );
    },
    onSuccess: (rider) => {
      queryClient.setQueryData(meKey(), rider);
      void queryClient.invalidateQueries({ queryKey: activeKey() });
    },
  });
}

/** The delivery the partner is on, or null. Polled so a new assignment shows up by itself. */
export function useActiveDelivery(enabled: boolean) {
  const { api } = useApiClient();
  return useQuery<RiderDelivery | null, ApiError>({
    queryKey: activeKey(),
    queryFn: async () => (await unwrap(api.GET('/rider/deliveries/active'))) ?? null,
    enabled,
    refetchInterval: 10_000,
  });
}

export function useRiderDelivery(id: string) {
  const { api } = useApiClient();
  return useQuery<RiderDelivery, ApiError>({
    queryKey: qk.rider.delivery(id),
    queryFn: () =>
      unwrap(api.GET('/rider/deliveries/{deliveryId}', { params: { path: { deliveryId: id } } })),
    refetchInterval: 15_000,
  });
}

export type Milestone = 'arrived-at-restaurant' | 'picked-up' | 'arrived-at-drop' | 'delivered';

/**
 * Records one step of the delivery with the partner's position. The event id doubles as the
 * idempotency key, so a retry after a dropped connection is answered with the same result.
 */
export function useMilestone(delivery: RiderDelivery) {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<RiderDelivery, unknown, { step: Milestone; eventId: string }>({
    mutationFn: async ({ step, eventId }) => {
      const location = await currentPosition();
      const base = {
        clientEventId: eventId,
        occurredAt: new Date().toISOString(),
        location,
        expectedVersion: delivery.version,
      };
      const params = {
        path: { deliveryId: delivery.id },
        header: idempotencyHeaders(eventId),
      };
      switch (step) {
        case 'arrived-at-restaurant':
          return unwrap(
            api.POST('/rider/deliveries/{deliveryId}/arrived-at-restaurant', {
              params,
              body: base,
            }),
          );
        case 'picked-up':
          return unwrap(
            api.POST('/rider/deliveries/{deliveryId}/picked-up', { params, body: base }),
          );
        case 'arrived-at-drop':
          return unwrap(
            api.POST('/rider/deliveries/{deliveryId}/arrived-at-drop', { params, body: base }),
          );
        case 'delivered':
          return unwrap(
            api.POST('/rider/deliveries/{deliveryId}/delivered', {
              params,
              body: {
                ...base,
                codCollected: delivery.cod.required ? delivery.cod.amount : null,
              },
            }),
          );
      }
    },
    onSuccess: (next) => {
      queryClient.setQueryData(qk.rider.delivery(next.id), next);
      void queryClient.invalidateQueries({ queryKey: qk.rider.state() });
    },
  });
}

/** Tells the team the order cannot be handed over; the delivery waits for their answer. */
export function useReportUndeliverable(deliveryId: string) {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<
    RiderDelivery,
    ApiError,
    { reasonCode: string; note: string | null; key: string }
  >({
    mutationFn: ({ reasonCode, note, key }) =>
      unwrap(
        api.POST('/rider/deliveries/{deliveryId}/undeliverable-requests', {
          params: { path: { deliveryId }, header: idempotencyHeaders(key) },
          body: { reasonCode, note },
        }),
      ),
    onSuccess: (next) => {
      queryClient.setQueryData(qk.rider.delivery(next.id), next);
      void queryClient.invalidateQueries({ queryKey: qk.rider.state() });
    },
    // A refusal means the delivery is not where this screen thinks it is.
    onError: () => void queryClient.invalidateQueries({ queryKey: qk.rider.delivery(deliveryId) }),
  });
}

/** Logs a tap on "call the customer" (never the number), which "doesn't answer" needs twice. */
export function useLogCall(deliveryId: string) {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<{ callAttempts: number }, ApiError, void>({
    mutationFn: () =>
      unwrap(
        api.POST('/rider/deliveries/{deliveryId}/call-attempts', {
          params: {
            path: { deliveryId },
            header: idempotencyHeaders(newIdempotencyKey()),
          },
          body: { at: new Date().toISOString() },
        }),
      ),
    onSuccess: ({ callAttempts }) =>
      queryClient.setQueryData<RiderDelivery>(qk.rider.delivery(deliveryId), (d) =>
        d ? { ...d, undeliverable: { ...d.undeliverable, callAttempts } } : d,
      ),
  });
}

export function useCash() {
  const { api } = useApiClient();
  return useQuery<RiderCash, ApiError>({
    queryKey: cashKey(),
    queryFn: () => unwrap(api.GET('/rider/cash')),
  });
}

const historyKey = () => [...qk.rider.state(), 'history'] as const;

/** Finished deliveries, 20 a page; a finished step refreshes it with the rest of the rider state. */
export function useHistory() {
  const { api } = useApiClient();
  return useInfiniteQuery<
    RiderHistoryPage,
    ApiError,
    RiderHistoryPage[],
    ReturnType<typeof historyKey>,
    string | undefined
  >({
    queryKey: historyKey(),
    initialPageParam: undefined,
    queryFn: ({ pageParam }) =>
      unwrap(api.GET('/rider/history', { params: { query: { cursor: pageParam } } })),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    select: (data) => data.pages,
  });
}
