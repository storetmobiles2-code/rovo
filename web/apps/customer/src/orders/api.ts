import {
  type InfiniteData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import {
  type ApiError,
  type CreateOrderRequest,
  type CreateOrderResponse,
  idempotencyHeaders,
  type Order,
  type OrderStatus,
  type OrderSummary,
  qk,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';

/** Statuses after which nothing more happens to an order. */
const FINAL: ReadonlySet<OrderStatus> = new Set([
  'DELIVERED',
  'REJECTED',
  'CANCELLED',
  'UNDELIVERABLE',
  'PAYMENT_FAILED',
]);

export const isLive = (status: OrderStatus) => !FINAL.has(status);

/** How often an open order screen asks for news (there is no live stream yet). */
export const ORDER_POLL_MS = 10_000;

/** Places the order from a COD quote. `key` is the Idempotency-Key for this tap, reused on retry. */
export function usePlaceOrder() {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<CreateOrderResponse, ApiError, { key: string; body: CreateOrderRequest }>({
    mutationFn: ({ key, body }) =>
      unwrap(api.POST('/orders', { params: { header: idempotencyHeaders(key) }, body })),
    onSuccess: (res) => {
      queryClient.setQueryData(qk.orders.detail(res.order.id), res.order);
      void queryClient.invalidateQueries({ queryKey: qk.orders.all() });
    },
  });
}

/** One of the customer's orders, polled while it is still moving. */
export function useOrder(orderId: string) {
  const { api } = useApiClient();
  return useQuery<Order, ApiError>({
    queryKey: qk.orders.detail(orderId),
    queryFn: () => unwrap(api.GET('/orders/{orderId}', { params: { path: { orderId } } })),
    refetchInterval: (q) => (q.state.data && !isLive(q.state.data.status) ? false : ORDER_POLL_MS),
  });
}

type OrdersPage = { items: OrderSummary[]; nextCursor: string | null };

/** The customer's orders, newest first: ACTIVE (still moving) or PAST. */
export function useOrders(status: 'ACTIVE' | 'PAST') {
  const { api } = useApiClient();
  return useInfiniteQuery<
    OrdersPage,
    ApiError,
    InfiniteData<OrdersPage>,
    ReturnType<typeof qk.orders.list>,
    string | undefined
  >({
    queryKey: qk.orders.list({ status }),
    initialPageParam: undefined,
    queryFn: ({ pageParam }) =>
      unwrap(api.GET('/orders', { params: { query: { status, cursor: pageParam } } })),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    refetchInterval: status === 'ACTIVE' ? ORDER_POLL_MS * 3 : false,
  });
}

/** Customer cancel with a reason (doc 13 O-09/O-11). */
export function useCancelOrder(orderId: string) {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<Order, ApiError, { key: string; reasonCode: string }>({
    mutationFn: ({ key, reasonCode }) =>
      unwrap(
        api.POST('/orders/{orderId}/cancel', {
          params: { path: { orderId }, header: idempotencyHeaders(key) },
          body: { reasonCode },
        }),
      ),
    onSuccess: (order) => {
      queryClient.setQueryData(qk.orders.detail(orderId), order);
      void queryClient.invalidateQueries({ queryKey: qk.orders.all(), exact: false });
    },
  });
}
