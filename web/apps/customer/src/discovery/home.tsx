import { Link, useNavigate } from '@tanstack/react-router';
import { ChevronDown, MapPin, Store } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from '@rovo/i18n';
import {
  Button,
  Card,
  EmptyState,
  ErrorState,
  LanguageSwitcher,
  Select,
  SkeletonList,
  Switch,
} from '@rovo/ui';
import { useLocalName } from '../lib/names';
import { Screen } from '../lib/screen';
import { citySegment, useDeliveryLocation } from '../location/store';
import { type DiscoverFilters, type SortOrder, useCuisines, useRestaurants } from './api';
import { RestaurantCardView } from './card';

const SORTS: SortOrder[] = ['relevance', 'rating', 'eta', 'costLow', 'costHigh'];

/** Home and city pages (E17-S02): serviceable restaurants for the saved pin. */
export function HomeScreen() {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  const loc = useDeliveryLocation();

  if (!loc) return <FirstOpen />;

  return (
    <Screen
      title={
        <button
          type="button"
          onClick={() => void navigate({ to: '/location' })}
          className="flex max-w-full items-center gap-1 text-start"
          data-testid="home-location"
        >
          <MapPin aria-hidden className="size-5 shrink-0 text-primary" />
          <span className="sr-only">{t('home.deliverTo')}: </span>
          <span className="truncate">{loc.label}</span>
          <ChevronDown aria-hidden className="size-4 shrink-0" />
        </button>
      }
      testId="home-screen"
      actions={<LanguageSwitcher variant="icon" />}
    >
      <RestaurantList />
    </Screen>
  );
}

function FirstOpen() {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  return (
    <Screen title={t('brand.customer', { ns: 'common' })} testId="home-screen">
      <Card as="section" className="flex flex-col gap-4" data-testid="home-first-open">
        <h2 className="text-xl font-semibold">{t('home.greeting')}</h2>
        <p className="text-fg-muted">{t('home.setLocationBody')}</p>
        <LanguageSwitcher />
        <Button
          size="lg"
          fullWidth
          onClick={() => void navigate({ to: '/location' })}
          data-testid="home-set-location"
        >
          {t('home.setLocation')}
        </Button>
      </Card>
    </Screen>
  );
}

function RestaurantList() {
  const { t } = useTranslation('customer');
  const localName = useLocalName();
  const loc = useDeliveryLocation()!;
  const [filters, setFilters] = useState<DiscoverFilters>({
    veg: false,
    cuisine: null,
    sort: 'relevance',
  });
  const list = useRestaurants(loc, filters);
  const cuisines = useCuisines(loc.cityId);
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  const zone = list.data?.pages[0]?.zone;
  const city = citySegment(loc);

  return (
    <>
      {zone?.paused && (
        <Card role="status" className="border-warning bg-warning-bg" data-testid="zone-paused">
          <p className="font-semibold">{t('discovery.zonePaused')}</p>
          {zone.message && <p className="text-sm">{zone.message}</p>}
        </Card>
      )}

      {(cuisines.data ?? []).length > 0 && (
        <div
          role="group"
          aria-label={t('discovery.cuisines')}
          className="-mx-4 flex gap-2 overflow-x-auto px-4 pb-1"
          data-testid="cuisine-chips"
        >
          {[null, ...(cuisines.data ?? []).map((c) => c.code)].map((code) => {
            const c = cuisines.data?.find((x) => x.code === code);
            const pressed = filters.cuisine === code;
            return (
              <button
                key={code ?? 'all'}
                type="button"
                aria-pressed={pressed}
                onClick={() => setFilters((f) => ({ ...f, cuisine: code }))}
                className={`min-h-11 shrink-0 rounded-full border px-4 text-sm font-semibold ${pressed ? 'border-primary bg-primary text-on-primary' : 'border-border bg-surface text-fg'}`}
              >
                {c ? localName(c.name, c.nameI18n) : t('discovery.allCuisines')}
              </button>
            );
          })}
        </div>
      )}

      <div className="flex flex-wrap items-end justify-between gap-3">
        <Switch
          label={t('discovery.vegOnly')}
          checked={filters.veg}
          onCheckedChange={(veg) => setFilters((f) => ({ ...f, veg }))}
        />
        <Select
          label={t('discovery.sortLabel')}
          value={filters.sort}
          onValueChange={(v) => setFilters((f) => ({ ...f, sort: v as SortOrder }))}
          options={SORTS.map((s) => ({ value: s, label: t(`discovery.sort.${s}`) }))}
          className="min-w-40"
        />
      </div>

      {list.isPending ? (
        <SkeletonList rows={4} />
      ) : list.isError && items.length === 0 ? (
        <ErrorState error={list.error} onRetry={() => void list.refetch()} />
      ) : items.length === 0 ? (
        <EmptyState
          icon={<Store aria-hidden />}
          title={t('discovery.emptyTitle')}
          description={t('discovery.emptyBody')}
        />
      ) : (
        <section aria-labelledby="list-h">
          <h2 id="list-h" className="mb-3 text-lg font-semibold">
            {t('screens.home.title')}
          </h2>
          <ul className="flex flex-col gap-3" data-testid="restaurant-list">
            {items.map((card) => (
              <RestaurantCardView key={card.id} card={card} city={city} />
            ))}
          </ul>
          {list.hasNextPage && (
            <Button
              variant="secondary"
              fullWidth
              className="mt-3"
              loading={list.isFetchingNextPage}
              onClick={() => void list.fetchNextPage()}
            >
              {t('discovery.loadMore')}
            </Button>
          )}
        </section>
      )}

      <Link
        to="/legal/$doc"
        params={{ doc: 'ranking' }}
        className="text-sm text-fg-muted underline"
        data-testid="ranking-disclosure"
      >
        {t('discovery.rankingDisclosure')}
      </Link>
    </>
  );
}
