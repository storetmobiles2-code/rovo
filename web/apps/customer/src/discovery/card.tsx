import { Link } from '@tanstack/react-router';
import { Leaf } from 'lucide-react';
import type { RestaurantCard as Card } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Badge, Money, Rating } from '@rovo/ui';
import { formatClock } from '../lib/format';
import { localName, secondaryName } from '../lib/names';

/** Fewer ratings than this shows "New" instead of stars (CUS-DISC-001). */
const MIN_RATINGS = 5;

export function RestaurantCardView({ card, city }: { card: Card; city: string }) {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  const name = localName(card.name, card.nameI18n, lang);
  const other = secondaryName(card.name, card.nameI18n, lang);
  const orderable = card.availability === 'OPEN';
  const ratingCount = card.rating?.count ?? 0;
  const avg = card.rating?.avg;

  return (
    <li>
      <Link
        to="/$city/r/$restaurantId"
        params={{ city, restaurantId: card.id }}
        className="flex gap-3 rounded-lg border border-border-subtle bg-surface p-3 shadow-card"
        data-testid={`restaurant-card-${card.id}`}
      >
        <div className="relative size-24 shrink-0 overflow-hidden rounded-md bg-surface-muted">
          {card.image && (
            <img
              src={card.image.url}
              alt=""
              loading="lazy"
              decoding="async"
              width={96}
              height={96}
              className={`size-full object-cover ${orderable ? '' : 'grayscale'}`}
              style={
                card.image.dominantColor ? { backgroundColor: card.image.dominantColor } : undefined
              }
            />
          )}
        </div>
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <h3 className="truncate font-semibold text-fg">{name}</h3>
          {other && (
            <p
              className="truncate text-sm text-fg-muted"
              lang={lang.startsWith('te') ? 'en' : 'te'}
            >
              {other}
            </p>
          )}
          {(card.cuisines ?? []).length > 0 && (
            <p className="truncate text-sm text-fg-muted">{card.cuisines!.join(', ')}</p>
          )}
          <div className="flex flex-wrap items-center gap-2 text-sm">
            {typeof avg === 'number' && ratingCount >= MIN_RATINGS ? (
              <Rating value={avg} count={ratingCount} size={14} />
            ) : (
              <Rating value={0} isNew />
            )}
            {card.dietType === 'PURE_VEG' && (
              <Badge tone="success" icon={<Leaf aria-hidden className="size-3.5" />}>
                {t('discovery.pureVeg')}
              </Badge>
            )}
          </div>
          {orderable ? (
            <p className="flex flex-wrap gap-x-2 text-sm text-fg">
              {card.eta && (
                <span>
                  {t('discovery.eta', { min: card.eta.minMinutes, max: card.eta.maxMinutes })}
                </span>
              )}
              {card.deliveryFee && (
                <span data-testid="card-fee">
                  {t('discovery.deliveryFee')} <Money value={card.deliveryFee} />
                </span>
              )}
              {card.costForTwo && (
                <span className="text-fg-muted">
                  <Money value={card.costForTwo} /> {t('discovery.forTwo')}
                </span>
              )}
            </p>
          ) : (
            <p className="text-sm font-semibold text-warning" data-testid="card-unavailable">
              {card.availability === 'CLOSED' && card.opensAt
                ? t('discovery.closedOpensAt', { time: formatClock(card.opensAt, lang) })
                : t(`discovery.availability.${card.availability}`)}
            </p>
          )}
          {orderable && card.offerBadge && <Badge tone="brand">{card.offerBadge}</Badge>}
        </div>
      </Link>
    </li>
  );
}
