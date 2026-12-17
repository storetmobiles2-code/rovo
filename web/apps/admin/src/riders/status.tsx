import type { DeliveryStatus, RiderStatus } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Badge, type BadgeTone } from '@rovo/ui';
import type { RiderState } from './api';

const TONE: Record<RiderStatus, BadgeTone> = {
  APPLIED: 'neutral',
  UNDER_REVIEW: 'info',
  CHANGES_REQUESTED: 'warning',
  ACTIVE: 'success',
  SUSPENDED: 'danger',
  REJECTED: 'danger',
  OFFBOARDED: 'neutral',
};

const STATE_TONE: Record<RiderState, BadgeTone> = {
  OFFLINE: 'neutral',
  AVAILABLE: 'success',
  ON_DELIVERY: 'info',
};

const DELIVERY_TONE: Record<DeliveryStatus, BadgeTone> = {
  UNASSIGNED: 'warning',
  OFFERED: 'info',
  ASSIGNED: 'info',
  AT_RESTAURANT: 'info',
  PICKED_UP: 'info',
  AT_DROP: 'info',
  DELIVERED: 'success',
  FAILED: 'danger',
  CANCELLED: 'neutral',
};

export function RiderStatusBadge({ status }: { status: RiderStatus }) {
  const { t } = useTranslation('admin');
  return <Badge tone={TONE[status]}>{t(`riderStatus.${status}`)}</Badge>;
}

export function RiderStateBadge({ state }: { state: RiderState }) {
  const { t } = useTranslation('admin');
  return <Badge tone={STATE_TONE[state]}>{t(`riderState.${state}`)}</Badge>;
}

export function DeliveryStatusBadge({ status }: { status: DeliveryStatus }) {
  const { t } = useTranslation('admin');
  return <Badge tone={DELIVERY_TONE[status]}>{t(`deliveryStatus.${status}`)}</Badge>;
}
