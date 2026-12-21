// SPDX-License-Identifier: Apache-2.0
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { APPS, DEFAULT_ID_PREFIX, PLACEHOLDER_DOMAIN, resolveApp } from '../apps.mjs';

test('each app opens its own site, the same hosts the server uses (deploy/caddy/Caddyfile)', () => {
  const hosts = Object.fromEntries(
    Object.keys(APPS).map((app) => [app, resolveApp({ ROVO_MOBILE_APP: app, ROVO_DOMAIN: 'rovo.in' }, '1.0.0').url]),
  );
  assert.deepEqual(hosts, {
    customer: 'https://app.rovo.in',
    restaurant: 'https://restaurant.rovo.in',
    rider: 'https://rider.rovo.in',
  });
});

test('ids are unique, permanent-looking and use the prefix', () => {
  const ids = Object.keys(APPS).map((app) => resolveApp({ ROVO_MOBILE_APP: app }, '1.0.0').appId);
  assert.equal(new Set(ids).size, ids.length);
  for (const id of ids) assert.match(id, new RegExp(`^${DEFAULT_ID_PREFIX.replace('.', '\\.')}\\.[a-z]+$`));
  assert.equal(resolveApp({ ROVO_APP_ID_PREFIX: 'in.example.food' }, '1.0.0').appId, 'in.example.food.app');
});

test('defaults: customer app, placeholder domain, build 1', () => {
  const t = resolveApp({}, '1.2.3');
  assert.equal(t.app, 'customer');
  assert.equal(t.url, `https://app.${PLACEHOLDER_DOMAIN}`);
  assert.equal(t.build, 1);
  assert.equal(t.version, '1.2.3');
  assert.equal(t.cleartext, false);
  assert.equal(t.nativeDir, 'native/customer');
});

test('a test server URL is used as given; plain http only for local development', () => {
  assert.equal(resolveApp({ ROVO_MOBILE_URL: 'https://staging.rovo.in/x?y=1' }, '1.0.0').url, 'https://staging.rovo.in');
  assert.throws(() => resolveApp({ ROVO_MOBILE_URL: 'http://192.168.1.5:5173' }, '1.0.0'), /https/);
  const dev = resolveApp({ ROVO_MOBILE_URL: 'http://192.168.1.5:5173', ROVO_MOBILE_DEV: '1' }, '1.0.0');
  assert.equal(dev.url, 'http://192.168.1.5:5173');
  assert.equal(dev.cleartext, true);
});

test('bad input stops the build with a clear message', () => {
  assert.throws(() => resolveApp({ ROVO_MOBILE_APP: 'admin' }, '1.0.0'), /ROVO_MOBILE_APP/);
  assert.throws(() => resolveApp({ ROVO_DOMAIN: 'https://rovo.in' }, '1.0.0'), /ROVO_DOMAIN/);
  assert.throws(() => resolveApp({ ROVO_APP_ID_PREFIX: 'rovo' }, '1.0.0'), /ROVO_APP_ID_PREFIX/);
  assert.throws(() => resolveApp({ ROVO_APP_ID_PREFIX: 'com.Rovo-Food' }, '1.0.0'), /ROVO_APP_ID_PREFIX/);
  assert.throws(() => resolveApp({ ROVO_BUILD_NUMBER: '0' }, '1.0.0'), /ROVO_BUILD_NUMBER/);
  assert.throws(() => resolveApp({ ROVO_BUILD_NUMBER: '1.5' }, '1.0.0'), /ROVO_BUILD_NUMBER/);
  assert.throws(() => resolveApp({}, '1.0'), /version/);
});

test('partner apps keep the screen on; only the customer and rider apps ask for location', () => {
  assert.deepEqual(
    Object.fromEntries(Object.entries(APPS).map(([k, d]) => [k, [d.keepAwake, d.location]])),
    { customer: [false, true], restaurant: [true, false], rider: [true, true] },
  );
  for (const d of Object.values(APPS)) if (d.location) assert.ok(d.locationReason, 'iOS needs a reason');
});
