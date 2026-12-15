import { useQuery } from '@tanstack/react-query';
import { type ApiError, qk, type Serviceability, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { readRuntimeConfig } from '@rovo/shell';

/**
 * The OpenFreeMap public style: free, no key, attribution shown by MapLibre. It is for local
 * and test builds and as an emergency fallback only (doc 17 §14); production sets its own
 * `mapStyleUrl` in the runtime config.
 */
export const OPENFREEMAP_STYLE = 'https://tiles.openfreemap.org/styles/liberty';

/** The map style for this deployment, or null when production has none configured. */
export function mapStyleUrl(): string | null {
  const cfg = readRuntimeConfig();
  if (cfg.mapStyleUrl) return cfg.mapStyleUrl;
  return cfg.env === 'production' ? null : OPENFREEMAP_STYLE;
}

/** Which area a pin falls in, so the form can show "Area: …" or that we don't deliver there. */
export function usePinArea(pin: { lat: number; lng: number } | null) {
  const { api } = useApiClient();
  const lat = pin ? Number(pin.lat.toFixed(6)) : 0;
  const lng = pin ? Number(pin.lng.toFixed(6)) : 0;
  return useQuery<Serviceability, ApiError>({
    queryKey: qk.geo.serviceability(`${lat},${lng}`),
    queryFn: () => unwrap(api.GET('/public/serviceability', { params: { query: { lat, lng } } })),
    enabled: pin !== null,
    staleTime: 60_000,
  });
}
