import type { RestaurantStatus } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Badge, type BadgeTone } from '@rovo/ui';

const TONE: Record<RestaurantStatus, BadgeTone> = {
  DRAFT: 'neutral',
  SUBMITTED: 'info',
  CHANGES_REQUESTED: 'warning',
  ACTIVE: 'success',
  SUSPENDED: 'danger',
  REJECTED: 'danger',
  OFFBOARDED: 'neutral',
};

export function StatusBadge({ status }: { status: RestaurantStatus }) {
  const { t } = useTranslation('admin');
  return <Badge tone={TONE[status]}>{t(`restaurantStatus.${status}`)}</Badge>;
}
