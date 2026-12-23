import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { __setRuntimeConfig, readRuntimeConfig } from '@rovo/shell/runtime-config';
import { mapStyleUrl, OPENFREEMAP_STYLE } from './map-config';

afterEach(() => __setRuntimeConfig(null));

describe('map style', () => {
  it('uses the public style outside production only', () => {
    expect(mapStyleUrl()).toBe(OPENFREEMAP_STYLE);
    const production = { ...readRuntimeConfig(), env: 'production' as const };
    __setRuntimeConfig(production);
    expect(mapStyleUrl()).toBeNull();
    __setRuntimeConfig({ ...production, mapStyleUrl: '/map-style.json' });
    expect(mapStyleUrl()).toBe('/map-style.json');
  });

  it('draws our own city file, credits its makers and loads nothing from elsewhere', () => {
    const file = join(import.meta.dirname, '../../public/map-style.json');
    const style = JSON.parse(readFileSync(file, 'utf8')) as {
      sources: { city: { url: string; attribution: string } };
      glyphs?: string;
      sprite?: string;
    };
    expect(style.sources.city.url).toBe('pmtiles:///tiles/city.pmtiles');
    expect(style.sources.city.attribution).toContain('OpenStreetMap contributors');
    expect(style.sources.city.attribution).toContain('Protomaps');
    expect(style.glyphs ?? style.sprite).toBeUndefined();
  });
});
