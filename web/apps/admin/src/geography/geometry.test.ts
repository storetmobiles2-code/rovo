import { describe, expect, it } from 'vitest';
import { outlinePath, parseOutline, readPolygons, type Ring } from './geometry';

const square: Ring[] = [
  [
    [77.98, 16.73],
    [78.02, 16.73],
    [78.02, 16.77],
    [77.98, 16.77],
    [77.98, 16.73],
  ],
];

describe('zone outline', () => {
  it('reads a Polygon, a MultiPolygon, a Feature and a one-feature collection', () => {
    expect(readPolygons({ type: 'Polygon', coordinates: square })).toHaveLength(1);
    expect(readPolygons({ type: 'MultiPolygon', coordinates: [square, square] })).toHaveLength(2);
    const feature = { type: 'Feature', geometry: { type: 'Polygon', coordinates: square } };
    expect(readPolygons(feature)).toHaveLength(1);
    expect(readPolygons({ type: 'FeatureCollection', features: [feature] })).toHaveLength(1);
  });

  it('refuses what is not a polygon outline', () => {
    expect(parseOutline('not json')).toBeNull();
    expect(readPolygons({ type: 'Point', coordinates: [78, 16.7] })).toBeNull();
    expect(
      readPolygons({
        type: 'Polygon',
        coordinates: [
          [
            [78, 16.7],
            [78.1, 16.7],
          ],
        ],
      }),
    ).toBeNull();
    const feature = { type: 'Feature', geometry: { type: 'Polygon', coordinates: square } };
    expect(readPolygons({ type: 'FeatureCollection', features: [feature, feature] })).toBeNull();
  });

  it('draws the outline north up inside the box', () => {
    const path = outlinePath([square]);
    expect(path.startsWith('M')).toBe(true);
    expect(path.endsWith('Z')).toBe(true);
    const numbers = path.match(/-?\d+(\.\d+)?/g)!.map(Number);
    expect(Math.min(...numbers)).toBeGreaterThanOrEqual(4);
    expect(Math.max(...numbers)).toBeLessThanOrEqual(96);
    // The first point is the south-west corner, so it sits at the bottom of the box.
    expect(numbers[1]).toBe(96);
  });
});
