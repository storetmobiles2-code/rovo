export type GeoFailure = 'denied' | 'unavailable' | 'timeout' | 'unsupported';

export function isGeoFailure(e: unknown): e is GeoFailure {
  return e === 'denied' || e === 'unavailable' || e === 'timeout' || e === 'unsupported';
}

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
      { enableHighAccuracy: true, timeout: 15_000, maximumAge: 30_000 },
    );
  });
}
