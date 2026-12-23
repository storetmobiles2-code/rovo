import { useNavigate, useSearch } from '@tanstack/react-router';
import { Crosshair, MapPin } from 'lucide-react';
import { useMemo, useState } from 'react';
import type { City, Locality, Serviceability } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Button, Card, Input, LanguageSwitcher, Select, SkeletonList } from '@rovo/ui';
import { safeRedirect } from '@rovo/utils';
import { useLocalName } from '../lib/names';
import { QueryState, Screen } from '../lib/screen';
import {
  currentPosition,
  type GeoFailure,
  orderableCities,
  useCheckServiceability,
  useCities,
  useLocalities,
} from './api';
import { type DeliveryLocation, locationStore, useDeliveryLocation } from './store';
import { WaitlistForm } from './waitlist';

/** Statuses a customer can browse with (a paused zone still lists restaurants, with a banner). */
const BROWSABLE: ReadonlySet<Serviceability['status']> = new Set(['SERVICEABLE', 'ZONE_PAUSED']);
/** Refusals where "tell me when you arrive" makes sense (C-04). */
const WAITLIST: ReadonlySet<Serviceability['status']> = new Set([
  'OUTSIDE_SERVICE_AREA',
  'CITY_NOT_LIVE',
]);

interface Candidate {
  lat: number;
  lng: number;
  label: string;
  source: DeliveryLocation['source'];
  localityId: string | null;
}

/**
 * First open and "change location" (E17-S01): language pick, GPS or a locality list, then a
 * serviceability check. Only a pin we can deliver to (or one in a paused zone) is saved.
 */
export function LocationScreen() {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  const { redirect } = useSearch({ from: '/location' });
  const saved = useDeliveryLocation();
  const localName = useLocalName();
  const cities = useCities();
  const live = useMemo(() => orderableCities(cities.data), [cities.data]);
  const [cityId, setCityId] = useState<string | undefined>(undefined);
  const city: City | undefined = live.find((c) => c.id === cityId) ?? live[0];
  const [q, setQ] = useState('');
  const localities = useLocalities(city?.id, q.trim());
  // Areas are not asked for until a city is known, so `localities.isPending` alone would say
  // "loading" for ever when the cities fail to load.
  const listError = !cities.data ? cities.error : !localities.data ? localities.error : null;
  const check = useCheckServiceability();
  const [geoError, setGeoError] = useState<GeoFailure | null>(null);
  const [locating, setLocating] = useState(false);
  const [refused, setRefused] = useState<{ result: Serviceability; candidate: Candidate } | null>(
    null,
  );

  const done = () => void navigate({ to: safeRedirect(redirect, '/'), replace: true });

  async function choose(c: Candidate) {
    setRefused(null);
    const result = await check.mutateAsync({ lat: c.lat, lng: c.lng }).catch(() => null);
    if (!result) return;
    if (!BROWSABLE.has(result.status)) {
      setRefused({ result, candidate: c });
      return;
    }
    const cityOf = (cities.data ?? []).find((x) => x.id === result.cityId) ?? city;
    locationStore.set({
      lat: c.lat,
      lng: c.lng,
      label: result.localityGuess?.name && c.source === 'gps' ? result.localityGuess.name : c.label,
      source: c.source,
      cityId: result.cityId ?? cityOf?.id ?? null,
      cityCode: cityOf?.code.toLowerCase() ?? null,
      localityId: c.localityId ?? result.localityGuess?.id ?? null,
      status: result.status,
      savedAt: Date.now(),
    });
    done();
  }

  async function locateMe() {
    setGeoError(null);
    setLocating(true);
    try {
      const pos = await currentPosition();
      await choose({ ...pos, label: t('location.current'), source: 'gps', localityId: null });
    } catch (e) {
      setGeoError(typeof e === 'string' ? (e as GeoFailure) : 'unavailable');
    } finally {
      setLocating(false);
    }
  }

  const pickLocality = (l: Locality) => {
    if (!l.centroid) return;
    void choose({
      lat: l.centroid.lat,
      lng: l.centroid.lng,
      label: localName(l.name, l.nameI18n),
      source: 'locality',
      localityId: l.id,
    });
  };

  const busy = locating || check.isPending;

  return (
    <Screen
      title={t('location.title')}
      testId="location-screen"
      onBack={saved ? () => void navigate({ to: '/' }) : undefined}
    >
      <Card as="section" aria-labelledby="lang-h" className="flex flex-col gap-3">
        <h2 id="lang-h" className="font-semibold">
          {t('location.languageHeading')}
        </h2>
        <LanguageSwitcher />
      </Card>

      <section aria-labelledby="where-h" className="flex flex-col gap-3">
        <h2 id="where-h" className="text-lg font-semibold">
          {t('location.whereHeading')}
        </h2>
        <Button
          size="lg"
          onClick={() => void locateMe()}
          disabled={busy}
          data-testid="location-gps"
          fullWidth
          loading={locating}
          leadingIcon={<Crosshair aria-hidden className="size-5" />}
        >
          {locating ? t('location.locating') : t('location.useGps')}
        </Button>
        {geoError && (
          <p role="alert" className="text-sm text-danger" data-testid="location-gps-error">
            {t(`location.gpsError.${geoError}`)}
          </p>
        )}
        {check.isError && (
          <p role="alert" className="text-sm text-danger">
            {t('location.checkFailed')}
          </p>
        )}
      </section>

      {refused && (
        <Card
          as="section"
          aria-labelledby="refused-h"
          data-testid="location-not-serviceable"
          className="flex flex-col gap-2"
        >
          <div role="status" className="flex flex-col gap-2">
            <h2 id="refused-h" className="font-semibold">
              {t(`location.refused.${refused.result.status}.title`)}
            </h2>
            <p className="text-fg-muted">
              {t(`location.refused.${refused.result.status}.body`, {
                place: refused.candidate.label,
              })}
            </p>
            <p className="text-sm text-fg-muted">{t('location.refused.tryAnother')}</p>
          </div>
          {WAITLIST.has(refused.result.status) && (
            <WaitlistForm
              key={`${refused.candidate.lat},${refused.candidate.lng}`}
              pin={refused.candidate}
            />
          )}
        </Card>
      )}

      <section aria-labelledby="area-h" className="flex flex-col gap-3">
        <h2 id="area-h" className="text-lg font-semibold">
          {t('location.areaHeading')}
        </h2>
        {live.length > 1 && (
          <Select
            label={t('location.city')}
            value={city?.id ?? ''}
            onValueChange={setCityId}
            options={live.map((c) => ({ value: c.id, label: localName(c.name, c.nameI18n) }))}
          />
        )}
        <Input
          label={t('location.searchArea')}
          type="search"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          autoComplete="off"
          data-testid="location-search"
        />
        {listError ? (
          <QueryState
            isPending={false}
            error={listError}
            onRetry={() => void (cities.error ? cities.refetch() : localities.refetch())}
          />
        ) : cities.isPending || localities.isLoading ? (
          <SkeletonList rows={4} />
        ) : (localities.data ?? []).length === 0 ? (
          <p className="text-fg-muted">{t('location.noAreas')}</p>
        ) : (
          <ul
            className="flex flex-col divide-y divide-border-subtle rounded-lg border border-border-subtle bg-surface"
            data-testid="location-areas"
          >
            {(localities.data ?? []).map((l) => (
              <li key={l.id}>
                <button
                  type="button"
                  disabled={busy || !l.centroid}
                  onClick={() => pickLocality(l)}
                  className="flex min-h-12 w-full items-center gap-3 px-4 py-2 text-start disabled:opacity-60"
                >
                  <MapPin aria-hidden className="size-5 shrink-0 text-fg-muted" />
                  <span className="flex-1">{localName(l.name, l.nameI18n)}</span>
                  {l.pinCodes?.[0] && (
                    <span className="text-sm text-fg-muted">{l.pinCodes[0]}</span>
                  )}
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>
    </Screen>
  );
}
