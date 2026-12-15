import type { AdminCity, AdminZone } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Badge, type BadgeTone } from '@rovo/ui';

const CITY_TONE: Record<AdminCity['status'], BadgeTone> = {
  PLANNED: 'info',
  LIVE: 'success',
  PAUSED: 'warning',
  RETIRED: 'neutral',
};

export function CityStatusBadge({ status }: { status: AdminCity['status'] }) {
  const { t } = useTranslation('admin');
  return <Badge tone={CITY_TONE[status]}>{t(`geography.cityStatus.${status}`)}</Badge>;
}

const ZONE_TONE: Record<AdminZone['status'], BadgeTone> = {
  DRAFT: 'info',
  ACTIVE: 'success',
  INACTIVE: 'neutral',
};

export function ZoneStatusBadge({ zone }: { zone: AdminZone }) {
  const { t } = useTranslation('admin');
  if (zone.paused) return <Badge tone="warning">{t('geography.zoneStatus.PAUSED')}</Badge>;
  return <Badge tone={ZONE_TONE[zone.status]}>{t(`geography.zoneStatus.${zone.status}`)}</Badge>;
}
