import type { OrderStatus } from '@rovo/api-client';
import type { BadgeTone } from '@rovo/ui';

/** Milestones the tracking screen walks through for a delivery that goes to plan. */
export const MILESTONES = [
  'PLACED',
  'ACCEPTED',
  'PREPARING',
  'READY_FOR_PICKUP',
  'PICKED_UP',
  'DELIVERED',
] as const satisfies readonly OrderStatus[];

/** Index of `status` on the milestone track (-1 when the order left it). */
export const milestoneIndex = (status: OrderStatus) =>
  (MILESTONES as readonly OrderStatus[]).indexOf(status);

export function statusTone(status: OrderStatus): BadgeTone {
  switch (status) {
    case 'DELIVERED':
      return 'success';
    case 'REJECTED':
    case 'CANCELLED':
    case 'UNDELIVERABLE':
    case 'PAYMENT_FAILED':
      return 'danger';
    case 'PLACED':
    case 'PENDING_PAYMENT':
      return 'warning';
    default:
      return 'info';
  }
}
