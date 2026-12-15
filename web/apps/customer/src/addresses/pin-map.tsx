import { lazy, Suspense, useState } from 'react';
import { useTranslation } from '@rovo/i18n';
import { ErrorBoundary } from '@rovo/shell';
import { mapStyleUrl } from './map-config';

const MapView = lazy(() => import('./map-view'));

interface Props {
  center: { lat: number; lng: number };
  onMove: (p: { lat: number; lng: number }) => void;
}

/**
 * The pin-drop map with its fallbacks (R13, no pinless addresses): when the map can't start,
 * its tiles don't load in 8 s or no style is configured, the customer is told to use their
 * current location as the pin instead.
 */
export function PinMap({ center, onMove }: Props) {
  const { t } = useTranslation('customer');
  const [failed, setFailed] = useState(false);
  const styleUrl = mapStyleUrl();
  const fallback = (
    <p role="status" className="text-sm text-fg-muted" data-testid="address-map-failed">
      {t('addresses.mapFailed')}
    </p>
  );
  if (!styleUrl || failed) return fallback;
  return (
    <ErrorBoundary fallback={() => fallback}>
      <Suspense
        fallback={
          <div
            className="flex h-64 items-center justify-center rounded-md border border-border bg-surface-muted text-sm text-fg-muted"
            role="status"
          >
            {t('addresses.mapLoading')}
          </div>
        }
      >
        <MapView
          styleUrl={styleUrl}
          center={center}
          onMove={onMove}
          onFail={() => setFailed(true)}
        />
      </Suspense>
    </ErrorBoundary>
  );
}
