import type { OrderStatus } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Badge, type BadgeTone } from '@rovo/ui';

const TONE: Record<OrderStatus, BadgeTone> = {
  PENDING_PAYMENT: 'neutral',
  PLACED: 'warning',
  ACCEPTED: 'info',
  PREPARING: 'info',
  READY_FOR_PICKUP: 'info',
  PICKED_UP: 'info',
  DELIVERED: 'success',
  CANCELLED: 'danger',
  REJECTED: 'danger',
  UNDELIVERABLE: 'danger',
  PAYMENT_FAILED: 'danger',
};

export function OrderStatusBadge({ status }: { status: OrderStatus }) {
  const { t } = useTranslation('admin');
  return <Badge tone={TONE[status] ?? 'neutral'}>{t(`admin:orderStatus.${status}`)}</Badge>;
}
