import { useNavigate } from '@tanstack/react-router';
import { Link } from '@tanstack/react-router';
import { useEffect, useState } from 'react';
import { useTranslation } from '@rovo/i18n';
import { Button, EmptyState, ErrorState, Input, Money, SkeletonList, VegMarker } from '@rovo/ui';
import { localName } from '../lib/names';
import { Screen } from '../lib/screen';
import { citySegment, useDeliveryLocation } from '../location/store';
import { vegToFood } from '../restaurant/diet';
import { useSearch } from './api';
import { RestaurantCardView } from './card';

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const id = setTimeout(() => setV(value), ms);
    return () => clearTimeout(id);
  }, [value, ms]);
  return v;
}

/** Restaurant and dish search near the saved pin (E17-S02, E05-S07). */
export function SearchScreen() {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  const navigate = useNavigate();
  const loc = useDeliveryLocation();
  const [q, setQ] = useState('');
  const term = useDebounced(q, 300);
  const results = useSearch(loc, term);
  const city = citySegment(loc);

  if (!loc) {
    return (
      <Screen title={t('screens.search.title')} testId="search-screen">
        <EmptyState
          title={t('search.needLocation')}
          action={
            <Button
              onClick={() => void navigate({ to: '/location', search: { redirect: '/search' } })}
            >
              {t('home.setLocation')}
            </Button>
          }
        />
      </Screen>
    );
  }

  const restaurants = results.data?.restaurants ?? [];
  const dishes = results.data?.dishes ?? [];
  const searched = term.trim().length >= 2;

  return (
    <Screen title={t('screens.search.title')} testId="search-screen">
      <Input
        label={t('search.label')}
        hideLabel
        type="search"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        placeholder={t('search.placeholder')}
        autoComplete="off"
        enterKeyHint="search"
        data-testid="search-input"
      />

      {!searched ? (
        <p className="text-fg-muted">{t('search.hint')}</p>
      ) : results.isPending ? (
        <SkeletonList rows={4} />
      ) : results.isError ? (
        <ErrorState error={results.error} onRetry={() => void results.refetch()} />
      ) : restaurants.length === 0 && dishes.length === 0 ? (
        <EmptyState title={t('search.noResults', { q: term.trim() })} />
      ) : (
        <>
          {restaurants.length > 0 && (
            <section aria-labelledby="sr-h">
              <h2 id="sr-h" className="mb-3 text-lg font-semibold">
                {t('search.restaurants')}
              </h2>
              <ul className="flex flex-col gap-3">
                {restaurants.map((card) => (
                  <RestaurantCardView key={card.id} card={card} city={city} />
                ))}
              </ul>
            </section>
          )}
          {dishes.length > 0 && (
            <section aria-labelledby="sd-h">
              <h2 id="sd-h" className="mb-3 text-lg font-semibold">
                {t('search.dishes')}
              </h2>
              <ul
                className="flex flex-col divide-y divide-border-subtle rounded-lg border border-border-subtle bg-surface"
                data-testid="search-dishes"
              >
                {dishes.map((d, i) =>
                  d.item && d.restaurant ? (
                    <li key={`${d.restaurant.id}-${d.item.id}-${i}`}>
                      <Link
                        to="/$city/r/$restaurantId"
                        params={{ city, restaurantId: d.restaurant.id }}
                        search={{ item: d.item.id }}
                        className="flex items-center gap-3 px-4 py-3"
                      >
                        <VegMarker type={vegToFood(d.item.vegType)} />
                        <span className="flex min-w-0 flex-1 flex-col">
                          <span className="truncate font-semibold">
                            {localName(d.item.name, d.item.nameI18n, lang)}
                          </span>
                          <span className="truncate text-sm text-fg-muted">
                            {localName(d.restaurant.name, d.restaurant.nameI18n, lang)}
                          </span>
                        </span>
                        <Money value={d.item.price} />
                      </Link>
                    </li>
                  ) : null,
                )}
              </ul>
            </section>
          )}
        </>
      )}
    </Screen>
  );
}
