// SPDX-License-Identifier: Apache-2.0
//
// The three store apps. Each one opens the same web app that runs on its own site
// (app.<domain>, restaurant.<domain>, rider.<domain>; deploy/caddy/Caddyfile), so sign-in
// cookies, security headers and every web release work unchanged inside the app.
//
// App ids are permanent once an app is uploaded to a store. Change ROVO_APP_ID_PREFIX
// (or the ids below) before the first upload, never after.

/** @typedef {'customer' | 'restaurant' | 'rider'} MobileApp */

/**
 * @typedef {object} MobileAppDef
 * @property {string} idSuffix        appended to the id prefix (Play package name / Apple bundle id)
 * @property {string} name            name under the icon
 * @property {string} host            sub-domain of ROVO_DOMAIN the app opens
 * @property {'portrait' | 'any'} orientation
 * @property {string} mark            icon mark in docs/brand/
 * @property {string} iconBackground  icon background (docs/brand/README.md)
 * @property {string} splashBackground
 * @property {boolean} location       asks for location while the app is open (map pin, rider)
 * @property {boolean} keepAwake      screen stays on while the app is open (counter phone, rider on shift)
 * @property {string} [locationReason] shown by iOS when asking for location
 * @property {{ camera: string, photos: string }} [camera] reasons iOS shows for the document photo upload
 */

/** @type {Record<MobileApp, MobileAppDef>} */
export const APPS = {
  customer: {
    idSuffix: 'app',
    name: 'rovo',
    host: 'app',
    orientation: 'portrait',
    mark: 'rovo-mark-plate-512.png',
    iconBackground: '#FFFFFF',
    splashBackground: '#FFFFFF',
    location: true,
    keepAwake: false,
    locationReason: 'rovo uses your location to set the delivery pin on the map.',
  },
  restaurant: {
    idSuffix: 'partner',
    name: 'rovo Partner',
    host: 'restaurant',
    orientation: 'any',
    mark: 'rovo-mark-plate-512.png',
    iconBackground: '#0C1825',
    splashBackground: '#0C1825',
    location: false,
    keepAwake: true,
    camera: {
      camera: 'rovo Partner uses the camera to photograph your licence and documents when you join.',
      photos: 'rovo Partner opens your photos so you can choose a picture of your licence or documents.',
    },
  },
  rider: {
    idSuffix: 'rider',
    name: 'rovo Rider',
    host: 'rider',
    orientation: 'portrait',
    mark: 'rovo-mark-wheel-512.png',
    iconBackground: '#FFFFFF',
    splashBackground: '#FFFFFF',
    location: true,
    keepAwake: true,
    locationReason: 'rovo Rider shares your location while the app is open, so new orders near you reach you.',
  },
};

export const DEFAULT_ID_PREFIX = 'com.rovofood';

/** Domain used when none is set. Builds made with it only show the "can't connect" screen. */
export const PLACEHOLDER_DOMAIN = 'rovo.example';

const ID_PART = /^[a-z][a-z0-9_]*$/;
const DOMAIN = /^(?=.{1,253}$)([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/;

/**
 * Resolves the app to build from the environment.
 *
 * - ROVO_MOBILE_APP     customer | restaurant | rider (default customer)
 * - ROVO_DOMAIN         base domain, the same value the server uses
 * - ROVO_MOBILE_URL     full https URL to open instead (a test server); http only with ROVO_MOBILE_DEV=1
 * - ROVO_APP_ID_PREFIX  reverse-domain prefix for the app ids (default com.rovofood)
 * - ROVO_BUILD_NUMBER   whole number that grows with every store upload (default 1)
 *
 * @param {Record<string, string | undefined>} env
 * @param {string} version  marketing version, from package.json
 */
export function resolveApp(env, version) {
  const app = /** @type {MobileApp} */ (env.ROVO_MOBILE_APP || 'customer');
  const def = APPS[app];
  if (!def) throw new Error(`ROVO_MOBILE_APP must be one of ${Object.keys(APPS).join(', ')}; got "${app}"`);

  const prefix = (env.ROVO_APP_ID_PREFIX || DEFAULT_ID_PREFIX).toLowerCase();
  if (!prefix.split('.').every((p) => ID_PART.test(p)) || prefix.split('.').length < 2) {
    throw new Error(`ROVO_APP_ID_PREFIX must look like com.example; got "${prefix}"`);
  }

  const dev = env.ROVO_MOBILE_DEV === '1';
  let url;
  if (env.ROVO_MOBILE_URL) {
    const u = new URL(env.ROVO_MOBILE_URL);
    if (u.protocol !== 'https:' && !(dev && u.protocol === 'http:')) {
      throw new Error('ROVO_MOBILE_URL must use https (http only with ROVO_MOBILE_DEV=1)');
    }
    url = u.origin;
  } else {
    const domain = (env.ROVO_DOMAIN || PLACEHOLDER_DOMAIN).toLowerCase();
    if (!DOMAIN.test(domain)) throw new Error(`ROVO_DOMAIN is not a domain name: "${domain}"`);
    url = `https://${def.host}.${domain}`;
  }

  const build = Number(env.ROVO_BUILD_NUMBER || '1');
  if (!Number.isInteger(build) || build < 1 || build > 2_100_000_000) {
    throw new Error(`ROVO_BUILD_NUMBER must be a whole number from 1; got "${env.ROVO_BUILD_NUMBER}"`);
  }
  if (!/^\d+\.\d+\.\d+$/.test(version)) throw new Error(`version must be x.y.z; got "${version}"`);

  return {
    app,
    def,
    appId: `${prefix}.${def.idSuffix}`,
    url,
    cleartext: url.startsWith('http:'),
    version,
    build,
    nativeDir: `native/${app}`,
  };
}
