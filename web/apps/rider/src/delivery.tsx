import { getRouteApi, Link, useNavigate } from '@tanstack/react-router';
import { MapPin, Phone } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { isApiError, type RiderDelivery } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Button, Card, Checkbox, ErrorState, SkeletonList } from '@rovo/ui';
import { newIdempotencyKey } from '@rovo/utils';
import { type Milestone, useLogCall, useMilestone, useRiderDelivery } from './api';
import { isGeoFailure } from './geo';
import { Protected } from './guard';
import { errorMessage } from './lib/errors';
import { Screen } from './lib/screen';
import { CantDeliver } from './undeliverable';

const route = getRouteApi('/deliveries/$deliveryId');

export function DeliveryRoute() {
  const { deliveryId } = route.useParams();
  return (
    <Protected>
      <DeliveryScreen deliveryId={deliveryId} />
    </Protected>
  );
}

function DeliveryScreen({ deliveryId }: { deliveryId: string }) {
  const { t } = useTranslation('rider');
  const navigate = useNavigate();
  const query = useRiderDelivery(deliveryId);
  return (
    <Screen
      title={t('screens.delivery.title')}
      testId="delivery-screen"
      onBack={() => void navigate({ to: '/' })}
    >
      {query.data ? (
        <Flow delivery={query.data} />
      ) : query.isPending ? (
        <SkeletonList rows={5} />
      ) : (
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      )}
    </Screen>
  );
}

/** Directions open in the phone's maps app; no map is drawn here. */
function directions(p: { lat: number; lng: number }) {
  return `https://www.google.com/maps/dir/?api=1&destination=${p.lat},${p.lng}`;
}

const NEXT: Partial<Record<RiderDelivery['status'], Milestone>> = {
  ASSIGNED: 'arrived-at-restaurant',
  AT_RESTAURANT: 'picked-up',
  PICKED_UP: 'arrived-at-drop',
  AT_DROP: 'delivered',
};

function Flow({ delivery: d }: { delivery: RiderDelivery }) {
  const { t } = useTranslation(['rider', 'errors']);
  const fmt = useFormatters();
  const milestone = useMilestone(d);
  const logCall = useLogCall(d.id);
  // One event id per step, reused on retry so a repeat is recognised by the server.
  const [eventId, setEventId] = useState(newIdempotencyKey);
  const [cashTaken, setCashTaken] = useState(false);
  // While the team decides on a failed handover, the order can't be marked delivered.
  const next = d.undeliverable.request ? undefined : NEXT[d.status];
  const toPickup = d.status === 'ASSIGNED' || d.status === 'AT_RESTAURANT';
  const toDrop = d.status === 'PICKED_UP' || d.status === 'AT_DROP';
  const cod = d.cod.required ? d.cod.amount : null;

  const error = !milestone.error
    ? null
    : isGeoFailure(milestone.error)
      ? t(`rider:location.${milestone.error}`)
      : isApiError(milestone.error) && milestone.error.code === 'ORDER_INVALID_TRANSITION'
        ? t('rider:delivery.notReady')
        : errorMessage(milestone.error, t);

  const go = () => {
    if (!next) return;
    milestone.mutate(
      { step: next, eventId },
      {
        onSuccess: () => {
          setEventId(newIdempotencyKey());
          setCashTaken(false);
        },
      },
    );
  };

  if (d.status === 'DELIVERED' || d.status === 'CANCELLED' || d.status === 'FAILED') {
    return (
      <Card role="status" className="flex flex-col gap-3">
        <h2 className="text-lg font-semibold text-fg">{t(`rider:delivery.done.${d.status}`)}</h2>
        <p className="text-fg">
          {d.status === 'DELIVERED' && cod
            ? t('rider:delivery.cashNote', { amount: fmt.money(cod) })
            : t('rider:delivery.backHome')}
        </p>
        {d.status === 'FAILED' && <p className="text-fg">{t('rider:delivery.failedNote')}</p>}
        <Link
          to="/"
          className="inline-flex min-h-12 items-center justify-center rounded-md bg-primary px-4 font-semibold text-on-primary"
        >
          {t('rider:delivery.home')}
        </Link>
      </Card>
    );
  }

  return (
    <>
      <p className="font-semibold text-fg">
        {d.orderCode} · {t(`rider:deliveryStatus.${d.status}`)}
      </p>
      <Steps delivery={d} />
      {toPickup && (
        <Place
          heading={t('rider:delivery.pickup')}
          title={d.pickup.restaurantName}
          lines={[d.pickup.address, d.pickup.landmark]}
          note={t('rider:delivery.items', { count: d.pickup.itemCount })}
          phone={d.pickup.phone}
          callLabel={t('rider:delivery.callRestaurant')}
          mapsHref={directions(d.pickup.location)}
        />
      )}
      {toDrop && (
        <Place
          heading={t('rider:delivery.drop')}
          title={d.drop.customerFirstName}
          lines={[
            [d.drop.houseNo, d.drop.buildingStreet].filter(Boolean).join(', '),
            d.drop.landmark,
            d.drop.locality,
            d.drop.pinCode,
          ]}
          note={
            d.drop.instructions
              ? t('rider:delivery.instructions', { text: d.drop.instructions })
              : null
          }
          phone={d.drop.contactPhone}
          callLabel={t('rider:delivery.callCustomer', { name: d.drop.customerFirstName })}
          onCall={d.status === 'AT_DROP' ? () => logCall.mutate() : undefined}
          mapsHref={directions(d.drop.location)}
        />
      )}
      {cod && d.status !== 'AT_DROP' && (
        <p className="text-fg">{t('rider:delivery.codAhead', { amount: fmt.money(cod) })}</p>
      )}
      {next && d.status === 'AT_DROP' && cod && (
        <Card className="flex flex-col gap-2">
          <p className="text-xl font-semibold text-fg">
            {t('rider:delivery.collect', { amount: fmt.money(cod) })}
          </p>
          <Checkbox
            label={t('rider:delivery.collected', { amount: fmt.money(cod) })}
            checked={cashTaken}
            onCheckedChange={setCashTaken}
          />
        </Card>
      )}
      {error && (
        <p role="alert" className="font-medium text-danger">
          {error}
        </p>
      )}
      {next && (
        <Button
          size="lg"
          loading={milestone.isPending}
          disabled={d.status === 'AT_DROP' && !!cod && !cashTaken}
          onClick={go}
        >
          {t(`rider:delivery.action.${next}`)}
        </Button>
      )}
      {d.status === 'AT_DROP' && <CantDeliver delivery={d} />}
      {toPickup && (
        <div className="flex flex-col items-start text-sm text-fg-muted">
          <p>{t('rider:delivery.pickupTrouble')}</p>
          <Link to="/help" className="inline-flex min-h-11 items-center font-semibold text-link">
            {t('rider:screens.help.title')}
          </Link>
        </div>
      )}
    </>
  );
}

function Steps({ delivery: d }: { delivery: RiderDelivery }) {
  const { t } = useTranslation('rider');
  const order = ['ASSIGNED', 'AT_RESTAURANT', 'PICKED_UP', 'AT_DROP', 'DELIVERED'] as const;
  const at = order.indexOf(d.status as (typeof order)[number]);
  const keys = ['toRestaurant', 'atRestaurant', 'pickedUp', 'atDrop', 'delivered'] as const;
  return (
    <ol aria-label={t('delivery.progress')} className="flex gap-1">
      {keys.map((k, i) => (
        <li
          key={k}
          aria-current={i === at ? 'step' : undefined}
          className={`h-1.5 flex-1 rounded-full ${i <= at ? 'bg-primary' : 'bg-surface-muted'}`}
        >
          <span className="sr-only">
            {t(`steps.${k}`)}
            {i < at ? ` (${t('delivery.stepDone')})` : ''}
          </span>
        </li>
      ))}
    </ol>
  );
}

function Place({
  heading,
  title,
  lines,
  note,
  phone,
  callLabel,
  onCall,
  mapsHref,
}: {
  heading: string;
  title: string;
  lines: (string | null | undefined)[];
  note?: ReactNode;
  phone?: string | null;
  callLabel: string;
  onCall?: () => void;
  mapsHref: string;
}) {
  const { t } = useTranslation('rider');
  const action =
    'inline-flex min-h-12 flex-1 items-center justify-center gap-2 rounded-md border border-border px-3 font-semibold text-fg hover:bg-surface-muted';
  return (
    <Card as="section" aria-label={heading} className="flex flex-col gap-2">
      <p className="text-sm font-semibold text-fg-muted uppercase">{heading}</p>
      <p className="text-lg font-semibold text-fg">{title}</p>
      {lines.filter(Boolean).map((l) => (
        <p key={l} className="text-fg">
          {l}
        </p>
      ))}
      {note && <p className="text-fg-muted">{note}</p>}
      <div className="mt-1 flex gap-2">
        {phone && (
          <a href={`tel:${phone}`} onClick={onCall} className={action}>
            <Phone aria-hidden className="size-5" />
            {callLabel}
          </a>
        )}
        <a href={mapsHref} target="_blank" rel="noopener noreferrer" className={action}>
          <MapPin aria-hidden className="size-5" />
          {t('delivery.directions')}
        </a>
      </div>
    </Card>
  );
}
