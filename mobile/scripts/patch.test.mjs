// SPDX-License-Identifier: Apache-2.0
//
// Runs every change against Capacitor's own templates (shipped inside @capacitor/cli), so a
// Capacitor update that moves things around fails here and not on a phone.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { test } from 'node:test';
import { APPS } from '../apps.mjs';
import {
  patchAndroidManifest,
  patchAppDelegate,
  patchAppGradle,
  patchInfoPlist,
  patchMainActivity,
  patchPbxproj,
  renderOfflinePage,
} from './patch.mjs';

const cliAssets = join(dirname(createRequire(import.meta.url).resolve('@capacitor/cli/package.json')), 'assets');
const tpl = mkdtempSync(join(tmpdir(), 'rovo-cap-'));
execFileSync('tar', ['-xzf', join(cliAssets, 'android-template.tar.gz'), '-C', tpl]);
execFileSync('tar', ['-xzf', join(cliAssets, 'ios-spm-template.tar.gz'), '-C', tpl]);
const read = (p) => readFileSync(join(tpl, p), 'utf8');

const manifest = read('app/src/main/AndroidManifest.xml');
const activity = read('app/src/main/java/com/getcapacitor/myapp/MainActivity.java');
const gradle = read('app/build.gradle');
const plist = read('App/App/Info.plist');
const delegate = read('App/App/AppDelegate.swift');
const pbx = read('App/App.xcodeproj/project.pbxproj');

const twice = (fn, input, ...args) => {
  const once = fn(input, ...args);
  assert.equal(fn(once, ...args), once, `${fn.name} must change nothing the second time`);
  return once;
};

test('Android manifest: rider gets location and portrait; no backup of sign-in data', () => {
  const out = twice(patchAndroidManifest, manifest, APPS.rider);
  assert.match(out, /android:allowBackup="false"/);
  assert.match(out, /ACCESS_FINE_LOCATION/);
  assert.match(out, /ACCESS_COARSE_LOCATION/);
  assert.match(out, /android:screenOrientation="portrait"/);
  assert.doesNotMatch(out, /BACKGROUND_LOCATION|CAMERA/);
});

test('Android manifest: restaurant app asks for no location and turns with a tablet', () => {
  const out = twice(patchAndroidManifest, manifest, APPS.restaurant);
  assert.doesNotMatch(out, /LOCATION/);
  assert.doesNotMatch(out, /screenOrientation/);
});

test('MainActivity keeps the screen on only for the partner apps', () => {
  assert.match(twice(patchMainActivity, activity, APPS.rider), /FLAG_KEEP_SCREEN_ON/);
  assert.match(twice(patchMainActivity, activity, APPS.restaurant), /import android\.view\.WindowManager;/);
  assert.equal(patchMainActivity(activity, APPS.customer), activity);
});

test('Gradle version and build number', () => {
  const out = twice(patchAppGradle, gradle, { version: '1.4.0', build: 27 });
  assert.match(out, /versionCode 27\b/);
  assert.match(out, /versionName "1\.4\.0"/);
});

test('Info.plist: reasons, portrait and the export answer, each key once', () => {
  const out = twice(patchInfoPlist, plist, { ...APPS.customer, app: 'customer' });
  assert.match(out, /<key>NSLocationWhenInUseUsageDescription<\/key>\n\t<string>rovo uses your location/);
  assert.match(out, /<key>ITSAppUsesNonExemptEncryption<\/key>\n\t<false\/>/);
  assert.equal(out.match(/<key>UISupportedInterfaceOrientations<\/key>/g)?.length, 1);
  assert.match(out, /<key>UISupportedInterfaceOrientations<\/key>\n\t<array>\n\t\t<string>UIInterfaceOrientationPortrait<\/string>\n\t<\/array>/);
  assert.doesNotMatch(out, /NSCameraUsageDescription/);
  assert.ok(out.trimEnd().endsWith('</dict>\n</plist>'));
});

test('Info.plist: restaurant app explains the camera and photos and keeps every orientation', () => {
  const out = twice(patchInfoPlist, plist, { ...APPS.restaurant, app: 'restaurant' });
  assert.match(out, /NSCameraUsageDescription/);
  assert.match(out, /NSPhotoLibraryUsageDescription/);
  assert.doesNotMatch(out, /NSLocationWhenInUseUsageDescription/);
  assert.match(out, /UIInterfaceOrientationLandscapeLeft/);
});

test('AppDelegate keeps the screen on only for the partner apps', () => {
  assert.match(twice(patchAppDelegate, delegate, APPS.rider), /application\.isIdleTimerDisabled = true/);
  assert.equal(patchAppDelegate(delegate, APPS.customer), delegate);
});

test('Xcode project: version, build number, iPhone only', () => {
  const out = twice(patchPbxproj, pbx, { version: '2.0.1', build: 9 });
  assert.doesNotMatch(out, /MARKETING_VERSION = (?!2\.0\.1;)/);
  assert.doesNotMatch(out, /CURRENT_PROJECT_VERSION = (?!9;)/);
  assert.doesNotMatch(out, /TARGETED_DEVICE_FAMILY = (?!1;)/);
});

test('offline page reopens the app site and rejects anything that is not a plain origin', () => {
  const t = readFileSync(new URL('../offline.template.html', import.meta.url), 'utf8');
  const out = renderOfflinePage(t, 'https://app.rovo.in');
  assert.match(out, /var APP_URL = 'https:\/\/app\.rovo\.in';/);
  assert.doesNotMatch(out, /__ROVO_APP_URL__/);
  assert.match(out, /lang="te"/);
  assert.throws(() => renderOfflinePage(t, "https://x.in';alert(1)//"), /unexpected/);
});

test('a template that changed shape stops the build instead of skipping a change', () => {
  assert.throws(() => patchAndroidManifest('<manifest/>', APPS.rider), /template changed/);
  assert.throws(() => patchAppDelegate('class AppDelegate {}', APPS.rider), /template changed/);
});
