import { Link } from '@tanstack/react-router';
import { Store } from 'lucide-react';
import type { ReactNode } from 'react';
import type { PartnerRestaurant } from '@rovo/api-client';
import { useMe } from '@rovo/auth';
import { useTranslation } from '@rovo/i18n';
import { Button, EmptyState } from '@rovo/ui';
import { QueryState } from '../lib/screen';
import { useMyRestaurants } from '../onboarding/api';
import { pickOutlet } from './rules';

/** Renders `children(outlet)` once the current outlet is known, or the right empty state. */
export function WithOutlet({ children }: { children: (outlet: PartnerRestaurant) => ReactNode }) {
  const { t } = useTranslation('restaurant');
  const me = useMe();
  const query = useMyRestaurants();
  if (!query.data)
    return (
      <QueryState
        isPending={query.isPending}
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    );
  const outlet = pickOutlet(query.data, me?.activeContext);
  if (!outlet) {
    return (
      <EmptyState
        icon={<Store />}
        title={t('outlet.noneTitle')}
        description={t('outlet.noneBody')}
        action={
          <Button asChild variant="secondary">
            <Link to="/onboarding">{t('outlet.seeApplication')}</Link>
          </Button>
        }
      />
    );
  }
  return <>{children(outlet)}</>;
}
