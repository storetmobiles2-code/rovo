import { useMutation, useQuery } from '@tanstack/react-query';
import {
  type ApiError,
  type City,
  idempotencyHeaders,
  type Locality,
  qk,
  type Serviceability,
  unwrap,
  type WaitlistRequest,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';

export function useCities() {
  const { api } = useApiClient();
  return useQuery<City[], ApiError>({
    queryKey: qk.geo.cities(),
    queryFn: () => unwrap(api.GET('/public/cities')),
    staleTime: 5 * 60_000,
  });
}

export function useLocalities(cityId: string | undefined, q: string) {
  const { api } = useApiClient();
  return useQuery<Locality[], ApiError>({
    queryKey: [...qk.geo.localities(cityId ?? ''), q],
    queryFn: () =>
      unwrap(api.GET('/public/localities', { params: { query: { cityId, q: q || undefined } } })),
    enabled: Boolean(cityId),
    staleTime: 5 * 60_000,
  });
}

export function useCheckServiceability() {
  const { api } = useApiClient();
  return useMutation<Serviceability, ApiError, { lat: number; lng: number }>({
    mutationFn: ({ lat, lng }) =>
      unwrap(api.GET('/public/serviceability', { params: { query: { lat, lng } } })),
  });
}

/**
 * The version of the waitlist consent the customer agrees to (C-04: one SMS when rovo starts
 * delivering there). Change it whenever the consent wording changes.
 */
export const WAITLIST_NOTICE_VERSION = 'waitlist-sms-2026-12';

/** Joins the area waitlist. `key` is the Idempotency-Key for this sign-up, reused on retry. */
export function useJoinWaitlist() {
  const { api } = useApiClient();
  return useMutation<unknown, ApiError, { key: string; body: WaitlistRequest }>({
    mutationFn: ({ key, body }) =>
      unwrap(api.POST('/public/waitlist', { params: { header: idempotencyHeaders(key) }, body })),
  });
}

/** Cities customers can order in, live first. */
export function orderableCities(cities: City[] | undefined): City[] {
  return (cities ?? []).filter((c) => c.status === 'LIVE' || c.status === 'PAUSED');
}

export type GeoFailure = 'denied' | 'unavailable' | 'timeout' | 'unsupported';

/** One GPS fix as a promise; errors map to a reason the screen can explain. */
export function currentPosition(): Promise<{ lat: number; lng: number; accuracyM: number }> {
  return new Promise((resolve, reject) => {
    const geo = globalThis.navigator?.geolocation;
    if (!geo) {
      reject('unsupported' satisfies GeoFailure);
      return;
    }
    geo.getCurrentPosition(
      (p) =>
        resolve({
          lat: p.coords.latitude,
          lng: p.coords.longitude,
          accuracyM: Math.round(p.coords.accuracy),
        }),
      (err) =>
        reject(
          (err.code === 1
            ? 'denied'
            : err.code === 3
              ? 'timeout'
              : 'unavailable') satisfies GeoFailure,
        ),
      { enableHighAccuracy: true, timeout: 15_000, maximumAge: 60_000 },
    );
  });
}
