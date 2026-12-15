import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  type ApiError,
  idempotencyHeaders,
  ifMatch,
  type PartnerOrder,
  type PartnerOrderView,
  qk,
  type RejectOrderRequest,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { newIdempotencyKey } from '@rovo/utils';

/** How often the inbox asks for news (there is no live stream yet). New orders are polled faster. */
export const NEW_POLL_MS = 10_000;
export const VIEW_POLL_MS = 20_000;

type OrdersPage = { items: PartnerOrder[]; nextCursor: string | null };

const viewKey = (restaurantId: string, view: PartnerOrderView) =>
  [...qk.inbox.restaurant(restaurantId), view] as const;

/** One inbox tab's orders (first page, newest first), polled. */
export function usePartnerOrders(restaurantId: string, view: PartnerOrderView, enabled = true) {
  const { api } = useApiClient();
  return useQuery<OrdersPage, ApiError>({
    queryKey: viewKey(restaurantId, view),
    enabled,
    queryFn: () =>
      unwrap(
        api.GET('/partner/restaurants/{restaurantId}/orders', {
          params: { path: { restaurantId }, query: { view } },
        }),
      ),
    refetchInterval: view === 'NEW' ? NEW_POLL_MS : view === 'HISTORY' ? false : VIEW_POLL_MS,
  });
}

/** Tells the server an order reached the outlet's screen (stops the alert ladder, doc 13 O-05). */
export function useAckOrder(restaurantId: string) {
  const { api } = useApiClient();
  return useMutation<unknown, ApiError, string>({
    mutationFn: (orderId) =>
      unwrap(
        api.POST('/partner/restaurants/{restaurantId}/orders/{orderId}/ack', {
          params: { path: { restaurantId, orderId } },
        }),
      ),
  });
}

/**
 * One Idempotency-Key per order and action, kept until the action succeeds, so a retried tap
 * is the same command on the server.
 */
const keys = new Map<string, string>();
function keyFor(orderId: string, action: string): string {
  const id = `${orderId}:${action}`;
  let key = keys.get(id);
  if (!key) {
    key = newIdempotencyKey();
    keys.set(id, key);
  }
  return key;
}
const done = (orderId: string, action: string) => keys.delete(`${orderId}:${action}`);

export type OrderAction =
  | { kind: 'accept'; prepTimeMinutes: number }
  | { kind: 'reject'; body: RejectOrderRequest }
  | { kind: 'ready' };

/** Accept, reject or mark ready; refreshes every inbox tab afterwards. */
export function useOrderAction(restaurantId: string, order: PartnerOrder) {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  const path = { restaurantId, orderId: order.id };
  return useMutation<PartnerOrder, ApiError, OrderAction>({
    mutationFn: (a) => {
      const header = idempotencyHeaders(keyFor(order.id, a.kind));
      switch (a.kind) {
        case 'accept':
          return unwrap(
            api.POST('/partner/restaurants/{restaurantId}/orders/{orderId}/accept', {
              params: { path, header: { ...header, 'If-Match': ifMatch(order.version) } },
              body: { prepTimeMinutes: a.prepTimeMinutes },
            }),
          );
        case 'reject':
          return unwrap(
            api.POST('/partner/restaurants/{restaurantId}/orders/{orderId}/reject', {
              params: { path, header },
              body: a.body,
            }),
          );
        case 'ready':
          return unwrap(
            api.POST('/partner/restaurants/{restaurantId}/orders/{orderId}/ready', {
              params: { path, header },
            }),
          );
      }
    },
    onSuccess: (_, a) => done(order.id, a.kind),
    onError: (err, a) => {
      // The order moved on or changed under us: start a fresh command after the refresh.
      if (err.status === 409 || err.status === 412 || err.status === 422) done(order.id, a.kind);
    },
    onSettled: () =>
      void queryClient.invalidateQueries({ queryKey: qk.inbox.restaurant(restaurantId) }),
  });
}
