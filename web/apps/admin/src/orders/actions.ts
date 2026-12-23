import { useMutation, useQueryClient } from '@tanstack/react-query';
import {
  type AdminDelivery,
  type AdminOrder,
  type AdminOrderResult,
  type ApiError,
  type FaultParty,
  idempotencyHeaders,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';

export const FAULT_PARTIES: readonly FaultParty[] = [
  'CUSTOMER',
  'RESTAURANT',
  'RIDER',
  'PLATFORM',
  'NONE',
];

/** Why ops cancel an order (reason_codes ORDER_CANCEL for admins): who is usually at fault, and whether a note is needed. */
export const CANCEL_REASONS: Record<string, { fault: FaultParty; note: boolean }> = {
  RESTAURANT_CANNOT_FULFIL: { fault: 'RESTAURANT', note: true },
  NO_RIDER_AVAILABLE: { fault: 'PLATFORM', note: false },
  ZONE_PAUSED: { fault: 'PLATFORM', note: false },
  CUSTOMER_REQUEST_AFTER_GRACE: { fault: 'CUSTOMER', note: true },
  CUSTOMER_UNREACHABLE_BEFORE_PICKUP: { fault: 'CUSTOMER', note: true },
  RIDER_ACCIDENT: { fault: 'RIDER', note: true },
  FOOD_DAMAGED: { fault: 'RIDER', note: true },
  FRAUD_SUSPECTED: { fault: 'CUSTOMER', note: true },
  DUPLICATE_ORDER: { fault: 'CUSTOMER', note: false },
  ADMIN_OTHER: { fault: 'NONE', note: true },
};

/** Who a failed handover is usually put down to (reason_codes DELIVERY_FAIL). */
export function failureFault(reasonCode: string): FaultParty {
  return reasonCode === 'UNSAFE_LOCATION' || reasonCode === 'RIDER_OTHER' ? 'NONE' : 'CUSTOMER';
}

const COOKED: ReadonlySet<AdminOrder['status']> = new Set([
  'PREPARING',
  'READY_FOR_PICKUP',
  'PICKED_UP',
]);

/** What the restaurant gets when an order ends without a delivery (doc 13 §6.2). */
export function restaurantPay(
  status: AdminOrder['status'],
  fault: FaultParty,
  undeliverable = false,
): 'NOTHING' | 'FOOD' | 'AS_DELIVERED' {
  if (!COOKED.has(status) || fault === 'RESTAURANT') return 'NOTHING';
  return undeliverable && fault === 'CUSTOMER' ? 'AS_DELIVERED' : 'FOOD';
}

/** Whether ending the order counts against the customer's cash on delivery. */
export function countsAgainstCustomer(status: AdminOrder['status'], fault: FaultParty): boolean {
  return fault === 'CUSTOMER' && COOKED.has(status);
}

/** An action may have moved the order, its delivery and its rider: read them all again. */
function useRefresh() {
  const queryClient = useQueryClient();
  return () => {
    for (const entity of ['orders', 'deliveries', 'riders', 'daily-cash'])
      void queryClient.invalidateQueries({ queryKey: ['admin', entity] });
  };
}

export type OrderAction =
  | { kind: 'cancel'; reasonCode: string; faultParty: FaultParty; note: string | null }
  | { kind: 'accept'; prepTimeMinutes: number; reason: string }
  | { kind: 'ready'; reason: string };

type Wrap = <T>(fn: () => Promise<T>) => Promise<T>;

/** Ops commands on one order; `wrap` adds the step-up retry a cancel after pickup needs. */
export function useOrderAction(orderId: string, wrap: Wrap) {
  const { api } = useApiClient();
  const refresh = useRefresh();
  return useMutation<AdminOrderResult, unknown, { action: OrderAction; key: string }>({
    mutationFn: ({ action, key }) => {
      const params = { path: { orderId }, header: idempotencyHeaders(key) };
      switch (action.kind) {
        case 'cancel':
          return wrap(
            () =>
              unwrap(
                api.POST('/admin/orders/{orderId}/cancel', {
                  params,
                  body: {
                    reasonCode: action.reasonCode,
                    faultParty: action.faultParty,
                    // Every order is cash on delivery today, so there is never money to give back.
                    refundPolicy: 'NONE',
                    note: action.note,
                  },
                }),
              ) as Promise<AdminOrderResult>,
          );
        case 'accept':
          return unwrap(
            api.POST('/admin/orders/{orderId}/accept-on-behalf', {
              params,
              body: { prepTimeMinutes: action.prepTimeMinutes, reason: action.reason },
            }),
          );
        case 'ready':
          return unwrap(
            api.POST('/admin/orders/{orderId}/ready-on-behalf', {
              params,
              body: { reason: action.reason },
            }),
          );
      }
    },
    // Also after a refusal: the order usually moved on while the dialog was open.
    onSettled: refresh,
  });
}

export type UndeliverableDecision =
  | { kind: 'confirm'; faultParty: FaultParty; note: string | null }
  | { kind: 'reject'; note: string };

/** Decides a rider's open "can't deliver" request. */
export function useDecideUndeliverable(deliveryId: string) {
  const { api } = useApiClient();
  const refresh = useRefresh();
  return useMutation<AdminDelivery, ApiError, { decision: UndeliverableDecision; key: string }>({
    mutationFn: ({ decision, key }) => {
      const params = { path: { deliveryId }, header: idempotencyHeaders(key) };
      return decision.kind === 'confirm'
        ? unwrap(
            api.POST('/admin/deliveries/{deliveryId}/undeliverable/confirm', {
              params,
              body: { faultParty: decision.faultParty, note: decision.note },
            }),
          )
        : unwrap(
            api.POST('/admin/deliveries/{deliveryId}/undeliverable/reject', {
              params,
              body: { note: decision.note },
            }),
          );
    },
    onSettled: refresh,
  });
}

/** Switches cash on delivery back on for a customer. */
export function useAllowCod(customerId: string) {
  const { api } = useApiClient();
  const refresh = useRefresh();
  return useMutation<unknown, ApiError, { reason: string; key: string }>({
    mutationFn: ({ reason, key }) =>
      unwrap(
        api.POST('/admin/users/{id}/cod-status', {
          params: { path: { id: customerId }, header: idempotencyHeaders(key) },
          body: { status: 'ENABLED', reason },
        }),
      ),
    onSettled: refresh,
  });
}
