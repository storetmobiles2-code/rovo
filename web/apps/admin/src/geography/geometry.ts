/**
 * Reads a pasted GeoJSON zone outline (doc 16 §8.4: V1 zones are pasted, not drawn) far enough
 * to preview it. The server does the real checks (validity, size, distance from the city).
 */
export type Ring = [number, number][];

function isPoint(v: unknown): v is [number, number] {
  return (
    Array.isArray(v) &&
    v.length >= 2 &&
    typeof v[0] === 'number' &&
    typeof v[1] === 'number' &&
    Number.isFinite(v[0]) &&
    Number.isFinite(v[1])
  );
}

function rings(polygon: unknown): Ring[] | null {
  if (!Array.isArray(polygon) || polygon.length === 0) return null;
  const out: Ring[] = [];
  for (const ring of polygon) {
    if (!Array.isArray(ring) || ring.length < 4 || !ring.every(isPoint)) return null;
    out.push(ring.map((p) => [p[0], p[1]]));
  }
  return out;
}

function geometryOf(value: unknown): unknown {
  if (typeof value !== 'object' || value === null) return null;
  const v = value as Record<string, unknown>;
  if (v.type === 'FeatureCollection') {
    const features = v.features;
    return Array.isArray(features) && features.length === 1 ? geometryOf(features[0]) : null;
  }
  if (v.type === 'Feature') return geometryOf(v.geometry);
  return v;
}

/** The polygons of a Polygon or MultiPolygon (bare, in a Feature, or a one-feature collection). */
export function readPolygons(value: unknown): Ring[][] | null {
  const g = geometryOf(value) as { type?: unknown; coordinates?: unknown } | null;
  if (!g) return null;
  if (g.type === 'Polygon') {
    const r = rings(g.coordinates);
    return r ? [r] : null;
  }
  if (g.type === 'MultiPolygon' && Array.isArray(g.coordinates) && g.coordinates.length > 0) {
    const out: Ring[][] = [];
    for (const p of g.coordinates) {
      const r = rings(p);
      if (!r) return null;
      out.push(r);
    }
    return out;
  }
  return null;
}

/** Parses pasted text; `null` when it is not JSON or not a polygon outline. */
export function parseOutline(text: string): { value: unknown; polygons: Ring[][] } | null {
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    return null;
  }
  const polygons = readPolygons(value);
  return polygons ? { value, polygons } : null;
}

/**
 * SVG path data for the outline, fitted into a `size`-unit square with north up. Longitude is
 * scaled by cos(latitude) so the shape is not stretched sideways.
 */
export function outlinePath(polygons: Ring[][], size = 100, pad = 4): string {
  const points = polygons.flat(2);
  if (points.length === 0) return '';
  const midLat = (Math.min(...points.map((p) => p[1])) + Math.max(...points.map((p) => p[1]))) / 2;
  const k = Math.cos((midLat * Math.PI) / 180);
  const xs = points.map((p) => p[0] * k);
  const ys = points.map((p) => p[1]);
  const minX = Math.min(...xs);
  const maxY = Math.max(...ys);
  const span = Math.max(Math.max(...xs) - minX, maxY - Math.min(...ys)) || 1;
  const scale = (size - 2 * pad) / span;
  const f = (n: number) => Math.round(n * 100) / 100;
  return polygons
    .flatMap((poly) =>
      poly.map(
        (ring) =>
          ring
            .map(
              ([lng, lat], i) =>
                `${i === 0 ? 'M' : 'L'}${f(pad + (lng * k - minX) * scale)} ${f(pad + (maxY - lat) * scale)}`,
            )
            .join(' ') + ' Z',
      ),
    )
    .join(' ');
}
