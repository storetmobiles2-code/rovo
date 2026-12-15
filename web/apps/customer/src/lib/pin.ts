/** `lat,lng` rounded to about 10 m, for query keys that should not refetch on GPS jitter. */
export function pinKey(pin: { lat: number; lng: number }): string {
  return `${pin.lat.toFixed(4)},${pin.lng.toFixed(4)}`;
}
