import { useEffect, useState } from 'react';
import { useTranslation } from '@rovo/i18n';
import { EmptyState, ErrorState, Field, inputClass, SkeletonList } from '@rovo/ui';
import { useCities } from './api';
import { CityCard } from './city';
import { LocalitiesSection } from './localities';
import { ZonesSection } from './zones';

/** Cities, delivery zones and localities (doc 07 A-40 – A-42, A-44; doc 16 §8–9). */
export function GeographyScreen() {
  const { t } = useTranslation(['admin', 'common']);
  const cities = useCities();
  const [cityId, setCityId] = useState('');
  const items = cities.data?.items;
  useEffect(() => {
    if (items?.length && !items.some((c) => c.id === cityId)) setCityId(items[0]!.id);
  }, [items, cityId]);
  const city = items?.find((c) => c.id === cityId);
  return (
    <section
      data-testid="zones-screen"
      aria-labelledby="screen-title"
      className="mx-auto flex w-full max-w-5xl flex-col gap-4"
    >
      <h1 id="screen-title" className="text-2xl font-semibold text-fg">
        {t('admin:screens.zones.title')}
      </h1>
      {cities.isPending ? (
        <SkeletonList rows={4} />
      ) : cities.isError ? (
        <ErrorState error={cities.error} onRetry={() => void cities.refetch()} />
      ) : !items?.length ? (
        <EmptyState
          title={t('admin:geography.noCities')}
          description={t('admin:geography.noCitiesHint')}
        />
      ) : (
        <>
          {items.length > 1 && (
            <Field label={t('admin:geography.city')} className="w-full sm:w-72">
              {(field) => (
                <select
                  {...field}
                  className={inputClass}
                  value={cityId}
                  onChange={(e) => setCityId(e.target.value)}
                >
                  {items.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.name}
                    </option>
                  ))}
                </select>
              )}
            </Field>
          )}
          {city && (
            <>
              <CityCard city={city} />
              <ZonesSection city={city} />
              <LocalitiesSection city={city} />
            </>
          )}
        </>
      )}
    </section>
  );
}
