// SPDX-License-Identifier: Apache-2.0
//
// Text changes applied to the native projects that `cap add` generates. Each function takes
// the file's text and returns the new text. Running one twice changes nothing more (scripts/
// prepare.mjs runs them on every build), and each throws if Capacitor's template changes so
// much that the change can no longer be applied, rather than silently skipping it.

/** @typedef {import('../apps.mjs').MobileAppDef} MobileAppDef */

/** @param {string} text @param {string} needle @param {string} file */
function mustContain(text, needle, file) {
  if (!text.includes(needle)) {
    throw new Error(`${file}: expected to find ${JSON.stringify(needle)}; has Capacitor's template changed?`);
  }
}

const LOCATION_PERMISSIONS = [
  'android.permission.ACCESS_COARSE_LOCATION',
  'android.permission.ACCESS_FINE_LOCATION',
];

/**
 * AndroidManifest.xml: location permission for the map pin and rider pings (foreground only),
 * portrait lock, and no cloud backup of the app's data (it holds the sign-in cookies).
 * @param {string} xml
 * @param {MobileAppDef} def
 */
export function patchAndroidManifest(xml, def) {
  const file = 'AndroidManifest.xml';
  mustContain(xml, 'android:allowBackup=', file);
  mustContain(xml, 'android:name=".MainActivity"', file);
  mustContain(xml, '<uses-permission android:name="android.permission.INTERNET" />', file);

  let out = xml.replace('android:allowBackup="true"', 'android:allowBackup="false"');

  if (def.location) {
    for (const p of LOCATION_PERMISSIONS) {
      if (!out.includes(`android:name="${p}"`)) {
        out = out.replace(
          '<uses-permission android:name="android.permission.INTERNET" />',
          `<uses-permission android:name="android.permission.INTERNET" />\n    <uses-permission android:name="${p}" />`,
        );
      }
    }
  }

  if (def.orientation === 'portrait' && !out.includes('android:screenOrientation=')) {
    out = out.replace(
      'android:name=".MainActivity"',
      'android:name=".MainActivity"\n            android:screenOrientation="portrait"',
    );
  }
  return out;
}

/**
 * MainActivity.java: keep the screen on while the app is open, for the restaurant's counter
 * phone and the rider on shift. Android drops the flag when the app goes to the background.
 * @param {string} java
 * @param {MobileAppDef} def
 */
export function patchMainActivity(java, def) {
  const file = 'MainActivity.java';
  mustContain(java, 'super.onCreate(savedInstanceState);', file);
  if (!def.keepAwake || java.includes('FLAG_KEEP_SCREEN_ON')) return java;
  return java
    .replace('import android.os.Bundle;', 'import android.os.Bundle;\nimport android.view.WindowManager;')
    .replace(
      'super.onCreate(savedInstanceState);',
      'super.onCreate(savedInstanceState);\n        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);',
    );
}

/**
 * app/build.gradle: version shown in the store and the build number each upload must raise.
 * @param {string} gradle
 * @param {{ version: string, build: number }} v
 */
export function patchAppGradle(gradle, v) {
  const file = 'app/build.gradle';
  if (!/versionCode \d+/.test(gradle)) mustContain(gradle, 'versionCode', file);
  if (!/versionName "[^"]*"/.test(gradle)) mustContain(gradle, 'versionName', file);
  return gradle
    .replace(/versionCode \d+/, `versionCode ${v.build}`)
    .replace(/versionName "[^"]*"/, `versionName "${v.version}"`);
}

/**
 * Sets or replaces one top-level key in an Info.plist. `value` is the raw plist XML.
 * @param {string} plist @param {string} key @param {string} value
 */
function setPlistKey(plist, key, value) {
  const existing = new RegExp(`\\t<key>${key}</key>\\s*\\n\\s*(<string>[^<]*</string>|<true/>|<false/>|<array>[\\s\\S]*?</array>)`);
  const entry = `\t<key>${key}</key>\n\t${value}`;
  if (existing.test(plist)) return plist.replace(existing, entry);
  const end = plist.lastIndexOf('</dict>');
  return `${plist.slice(0, end)}${entry}\n${plist.slice(end)}`;
}

/** @param {string} s */
const xmlText = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

/**
 * Info.plist: the reasons iOS shows when asking for location or the camera, portrait lock,
 * and the export-compliance answer (rovo only uses standard HTTPS, so Apple stops asking at
 * every upload).
 * @param {string} plist
 * @param {MobileAppDef & { app: string }} def
 */
export function patchInfoPlist(plist, def) {
  mustContain(plist, '<key>CFBundleDisplayName</key>', 'Info.plist');
  mustContain(plist, '</dict>\n</plist>', 'Info.plist');
  let out = setPlistKey(plist, 'ITSAppUsesNonExemptEncryption', '<false/>');
  if (def.location && def.locationReason) {
    out = setPlistKey(out, 'NSLocationWhenInUseUsageDescription', `<string>${xmlText(def.locationReason)}</string>`);
  }
  if (def.camera) {
    out = setPlistKey(out, 'NSCameraUsageDescription', `<string>${xmlText(def.camera.camera)}</string>`);
    out = setPlistKey(out, 'NSPhotoLibraryUsageDescription', `<string>${xmlText(def.camera.photos)}</string>`);
  }
  if (def.orientation === 'portrait') {
    out = setPlistKey(
      out,
      'UISupportedInterfaceOrientations',
      '<array>\n\t\t<string>UIInterfaceOrientationPortrait</string>\n\t</array>',
    );
  }
  return out;
}

/**
 * AppDelegate.swift: keep the screen on while the app is open (restaurant and rider).
 * @param {string} swift
 * @param {MobileAppDef} def
 */
export function patchAppDelegate(swift, def) {
  const anchor = 'didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {';
  mustContain(swift, anchor, 'AppDelegate.swift');
  if (!def.keepAwake || swift.includes('isIdleTimerDisabled')) return swift;
  return swift.replace(anchor, `${anchor}\n        application.isIdleTimerDisabled = true`);
}

/**
 * project.pbxproj: version, build number and iPhone-only (an iPad build would need its own
 * set of store screenshots; iPads still run the iPhone app).
 * @param {string} pbx
 * @param {{ version: string, build: number }} v
 */
export function patchPbxproj(pbx, v) {
  const file = 'project.pbxproj';
  mustContain(pbx, 'MARKETING_VERSION = ', file);
  mustContain(pbx, 'CURRENT_PROJECT_VERSION = ', file);
  mustContain(pbx, 'TARGETED_DEVICE_FAMILY = ', file);
  return pbx
    .replace(/MARKETING_VERSION = [^;]+;/g, `MARKETING_VERSION = ${v.version};`)
    .replace(/CURRENT_PROJECT_VERSION = [^;]+;/g, `CURRENT_PROJECT_VERSION = ${v.build};`)
    .replace(/TARGETED_DEVICE_FAMILY = [^;]+;/g, 'TARGETED_DEVICE_FAMILY = 1;');
}

/**
 * offline.html: the page the app shows when the site can't be reached; "Try again" reopens it.
 * @param {string} template
 * @param {string} url
 */
export function renderOfflinePage(template, url) {
  mustContain(template, '__ROVO_APP_URL__', 'offline.template.html');
  if (!/^https?:\/\/[a-z0-9.:-]+$/i.test(url)) throw new Error(`unexpected app URL: ${url}`);
  return template.replace('__ROVO_APP_URL__', url);
}
