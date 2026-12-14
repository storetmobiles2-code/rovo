import type { Serviceability } from '@rovo/api-client';
import { createPersistedStore, isObject } from '../lib/persisted';

/** The customer's chosen delivery pin (doc 17 §4: client state, key `rovo.location.v1`). */
export interface DeliveryLocation {
  lat: number;
  lng: number;
  /** Locality name, or a "current location" label for a GPS fix. */
  label: string;
  source: 'gps' | 'locality';
  cityId: string | null;
  /** City code for links (`/$city/r/...`); lower case. */
  cityCode: string | null;
  localityId: string | null;
  status: Serviceability['status'];
  savedAt: number;
}

function parse(raw: unknown): DeliveryLocation | null | undefined {
  if (raw === null) return null;
  if (!isObject(raw)) return undefined;
  const { lat, lng, label, source } = raw;
  if (typeof lat !== 'number' || typeof lng !== 'number' || typeof label !== 'string')
    return undefined;
  if (Math.abs(lat) > 90 || Math.abs(lng) > 180) return undefined;
  return {
    lat,
    lng,
    label,
    source: source === 'gps' ? 'gps' : 'locality',
    cityId: typeof raw.cityId === 'string' ? raw.cityId : null,
    cityCode: typeof raw.cityCode === 'string' ? raw.cityCode : null,
    localityId: typeof raw.localityId === 'string' ? raw.localityId : null,
    status:
      typeof raw.status === 'string' ? (raw.status as DeliveryLocation['status']) : 'SERVICEABLE',
    savedAt: typeof raw.savedAt === 'number' ? raw.savedAt : 0,
  };
}

export const LOCATION_STORAGE_KEY = 'rovo.location.v1';

export const locationStore = createPersistedStore<DeliveryLocation | null>(
  LOCATION_STORAGE_KEY,
  null,
  parse,
);

export const useDeliveryLocation = () => locationStore.use();

/** A city segment for links; the route does not depend on it, it only reads well. */
export const citySegment = (loc: DeliveryLocation | null): string => loc?.cityCode ?? 'city';
