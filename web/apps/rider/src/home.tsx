import { Link } from '@tanstack/react-router';
import { ChevronRight } from 'lucide-react';
import { useEffect } from 'react';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Badge, Button, Card, ErrorState, PageHeader, SkeletonList } from '@rovo/ui';
import { useActiveDelivery, useRiderMe, useSetAvailability } from './api';
import { isGeoFailure } from './geo';
import { Protected } from './guard';
import { errorMessage } from './lib/errors';

/** How often an online partner's position is refreshed while the app is open. */
const LOCATION_REFRESH_MS = 2 * 60_000;

export function HomeRoute() {
  return (
    <Protected>
      <HomeScreen />
    </Protected>
  );
}

function HomeScreen() {
  const { t } = useTranslation('rider');
  return (
    <div data-testid="home-screen" className="flex flex-col">
      <PageHeader title={t('screens.home.title')} />
      <main id="main" className="mx-auto flex w-full max-w-xl flex-col gap-4 p-4">
        <Body />
      </main>
    </div>
  );
}

function Body() {
  const { t } = useTranslation(['rider', 'errors']);
  const fmt = useFormatters();
  const me = useRiderMe();
  const availability = useSetAvailability();
  const state = me.data?.availability?.state ?? 'OFFLINE';
  const active = useActiveDelivery(state !== 'OFFLINE');
  const { mutate: setState } = availability;

  // Keep the partner's position fresh so ops can see who is nearest.
  useEffect(() => {
    if (state !== 'AVAILABLE') return;
    const id = setInterval(() => setState('AVAILABLE'), LOCATION_REFRESH_MS);
    return () => clearInterval(id);
  }, [state, setState]);

  if (me.isPending) return <SkeletonList rows={4} />;
  if (me.isError) return <ErrorState error={me.error} onRetry={() => void me.refetch()} />;
  const a = me.data?.availability;
  const error = availability.error
    ? isGeoFailure(availability.error)
      ? t(`rider:location.${availability.error}`)
      : errorMessage(availability.error, t)
    : null;
  const delivery = active.data;

  return (
    <>
      <Card as="section" aria-labelledby="status-heading" className="flex flex-col gap-3">
        <div className="flex items-center gap-2">
          <h2 id="status-heading" className="text-lg font-semibold text-fg">
            {t('rider:home.youAre')}
          </h2>
          <Badge tone={state === 'OFFLINE' ? 'neutral' : 'success'}>
            {t(`rider:home.state.${state}`)}
          </Badge>
        </div>
        <p className="text-fg">{t(`rider:home.stateBody.${state}`)}</p>
        {error && (
          <p role="alert" className="font-medium text-danger">
            {error}
          </p>
        )}
        {state === 'OFFLINE' && (
          <Button size="lg" loading={availability.isPending} onClick={() => setState('AVAILABLE')}>
            {t('rider:home.goOnline')}
          </Button>
        )}
        {state === 'AVAILABLE' && (
          <Button
            variant="secondary"
            loading={availability.isPending}
            onClick={() => setState('OFFLINE')}
          >
            {t('rider:home.goOffline')}
          </Button>
        )}
      </Card>
      {a?.codBlocked && (
        <Card role="status" className="border-warning">
          <p className="font-semibold text-fg">
            {t('rider:home.cashBlocked', { amount: fmt.money(a.cashInHand) })}
          </p>
          <Link
            to="/cash"
            className="mt-1 inline-flex min-h-11 items-center font-semibold text-link"
          >
            {t('rider:home.seeCash')}
          </Link>
        </Card>
      )}
      {delivery && (
        <Card as="section" aria-labelledby="delivery-heading" className="flex flex-col gap-2">
          <h2 id="delivery-heading" className="text-lg font-semibold text-fg">
            {t('rider:home.newDelivery')}
          </h2>
          <p className="text-fg">
            {t('rider:home.pickupFrom', { name: delivery.pickup.restaurantName })}
          </p>
          <p className="text-fg-muted">
            {t(`rider:deliveryStatus.${delivery.status}`)} · {delivery.orderCode}
            {delivery.cod.required
              ? ` · ${t('rider:home.collectCash', { amount: fmt.money(delivery.cod.amount) })}`
              : ''}
          </p>
          <Link
            to="/deliveries/$deliveryId"
            params={{ deliveryId: delivery.id }}
            className="inline-flex min-h-12 items-center justify-center gap-1 rounded-md bg-primary px-4 font-semibold text-on-primary"
          >
            {t('rider:home.openDelivery')}
            <ChevronRight aria-hidden className="size-5" />
          </Link>
        </Card>
      )}
    </>
  );
}
