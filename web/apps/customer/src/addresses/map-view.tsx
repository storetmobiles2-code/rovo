import 'maplibre-gl/dist/maplibre-gl.css';
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, MapPin } from 'lucide-react';
import { addProtocol, Map as MapLibre } from 'maplibre-gl';
import { Protocol } from 'pmtiles';
import { useEffect, useRef } from 'react';
import { useTranslation } from '@rovo/i18n';
import { IconButton } from '@rovo/ui';

/**
 * The MapLibre pin-drop (C-12, doc 17 §14). The pin is fixed in the centre and the customer
 * moves the map under it. This module is loaded lazily, so MapLibre never ships in the first
 * download of the app.
 */
export interface MapViewProps {
  styleUrl: string;
  /** Where the map starts, and where it jumps when the pin changes outside the map. */
  center: { lat: number; lng: number };
  /** Called when the customer moves the map (drag, zoom or an arrow button). */
  onMove: (p: { lat: number; lng: number }) => void;
  /** The map could not start (no WebGL) or its tiles did not load in time. */
  onFail: () => void;
}

/** How long the tiles get to load before we offer the current-location fallback (C-12). */
export const MAP_LOAD_TIMEOUT_MS = 8000;
/** Pixels an arrow button moves the map; about 10 m at the starting zoom. */
const NUDGE_PX = 40;
const START_ZOOM = 17;

// Production draws the map from one file on our own server (public/map-style.json); this reads the
// parts it needs with HTTP range requests. Other styles never use it.
addProtocol('pmtiles', new Protocol().tile);

export default function MapView({ styleUrl, center, onMove, onFail }: MapViewProps) {
  const { t } = useTranslation('customer');
  const box = useRef<HTMLDivElement>(null);
  const map = useRef<MapLibre | null>(null);
  // Keep the latest callbacks without rebuilding the map on every render.
  const cb = useRef({ onMove, onFail });
  cb.current = { onMove, onFail };

  useEffect(() => {
    if (!box.current) return;
    let m: MapLibre;
    try {
      m = new MapLibre({
        container: box.current,
        style: styleUrl,
        center: [center.lng, center.lat],
        zoom: START_ZOOM,
        dragRotate: false,
        pitchWithRotate: false,
        touchPitch: false,
        attributionControl: { compact: true },
      });
    } catch {
      // No WebGL, or the browser refused to create the map.
      cb.current.onFail();
      return;
    }
    map.current = m;
    m.touchZoomRotate.disableRotation();
    let loaded = false;
    const timer = window.setTimeout(() => {
      if (!loaded) cb.current.onFail();
    }, MAP_LOAD_TIMEOUT_MS);
    m.once('load', () => {
      loaded = true;
      window.clearTimeout(timer);
    });
    m.on('moveend', (e: { originalEvent?: unknown; nudge?: boolean }) => {
      // Only a move the customer made sets the pin; jumps we make ourselves do not.
      if (!e.originalEvent && !e.nudge) return;
      const c = m.getCenter();
      cb.current.onMove({ lat: c.lat, lng: c.lng });
    });
    return () => {
      window.clearTimeout(timer);
      map.current = null;
      m.remove();
    };
    // The map is built once per style; centre changes are handled below.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [styleUrl]);

  useEffect(() => {
    const m = map.current;
    if (!m) return;
    const c = m.getCenter();
    if (Math.abs(c.lat - center.lat) > 1e-7 || Math.abs(c.lng - center.lng) > 1e-7) {
      m.jumpTo({ center: [center.lng, center.lat] });
    }
  }, [center.lat, center.lng]);

  const nudge = (x: number, y: number) =>
    map.current?.panBy([x, y], { duration: 0 }, { nudge: true });

  return (
    <div className="flex flex-col gap-2">
      <div className="relative h-64 overflow-hidden rounded-md border border-border">
        <div
          ref={box}
          className="absolute inset-0"
          role="region"
          aria-label={t('addresses.mapLabel')}
          data-testid="address-map"
        />
        <MapPin
          aria-hidden
          className="pointer-events-none absolute left-1/2 top-1/2 size-9 -translate-x-1/2 -translate-y-full fill-primary text-fg drop-shadow"
        />
      </div>
      <div
        className="flex flex-wrap items-center gap-1"
        role="group"
        aria-label={t('addresses.nudge.group')}
      >
        <IconButton label={t('addresses.nudge.up')} onClick={() => nudge(0, -NUDGE_PX)}>
          <ArrowUp aria-hidden />
        </IconButton>
        <IconButton label={t('addresses.nudge.down')} onClick={() => nudge(0, NUDGE_PX)}>
          <ArrowDown aria-hidden />
        </IconButton>
        <IconButton label={t('addresses.nudge.left')} onClick={() => nudge(-NUDGE_PX, 0)}>
          <ArrowLeft aria-hidden />
        </IconButton>
        <IconButton label={t('addresses.nudge.right')} onClick={() => nudge(NUDGE_PX, 0)}>
          <ArrowRight aria-hidden />
        </IconButton>
      </div>
    </div>
  );
}
