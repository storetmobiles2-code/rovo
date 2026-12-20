#!/usr/bin/env node
// SPDX-License-Identifier: Apache-2.0
//
// Builds the native project for one store app and one platform:
//
//   node scripts/prepare.mjs <customer|restaurant|rider> <android|ios>
//
// 1. writes www/offline.html for this app,
// 2. runs `cap add` the first time (into native/<app>/<platform>, which git ignores),
// 3. applies the rovo changes in scripts/patch.mjs,
// 4. makes the icons and splash screens from docs/brand,
// 5. runs `cap sync`.
//
// The environment variables in apps.mjs (ROVO_DOMAIN, ROVO_BUILD_NUMBER, …) choose the site,
// ids and version. Safe to run again: every step leaves a prepared project as it is.
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';
import { APPS, resolveApp } from '../apps.mjs';
import {
  patchAndroidManifest,
  patchAppDelegate,
  patchAppGradle,
  patchInfoPlist,
  patchMainActivity,
  patchPbxproj,
  renderOfflinePage,
} from './patch.mjs';

const ROOT = dirname(dirname(fileURLToPath(import.meta.url)));
const BRAND = join(ROOT, '..', 'docs', 'brand');

const [app, platform] = process.argv.slice(2);
if (!app || !(app in APPS) || !['android', 'ios'].includes(platform ?? '')) {
  console.error('usage: node scripts/prepare.mjs <customer|restaurant|rider> <android|ios>');
  process.exit(2);
}

const env = { ...process.env, ROVO_MOBILE_APP: app };
const { version } = JSON.parse(readFileSync(join(ROOT, 'package.json'), 'utf8'));
const target = resolveApp(env, version);
const def = { ...target.def, app };

const run = (cmd, args) => execFileSync(cmd, args, { cwd: ROOT, env, stdio: 'inherit' });
const npx = (args) => run(process.platform === 'win32' ? 'npx.cmd' : 'npx', args);

function edit(path, fn) {
  const before = readFileSync(path, 'utf8');
  const after = fn(before);
  if (after !== before) writeFileSync(path, after);
}

function findFile(dir, name) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, entry.name);
    if (entry.isDirectory()) {
      const hit = findFile(p, name);
      if (hit) return hit;
    } else if (entry.name === name) {
      return p;
    }
  }
  return null;
}

console.log(`\n▶ ${target.def.name} (${target.appId}) ${version} build ${target.build} → ${target.url}\n`);

// 1. The "can't connect" page knows which site to reopen.
writeFileSync(
  join(ROOT, 'www', 'offline.html'),
  renderOfflinePage(readFileSync(join(ROOT, 'offline.template.html'), 'utf8'), target.url),
);

// 2. Native project.
const nativeRoot = join(ROOT, target.nativeDir, platform);
if (!existsSync(nativeRoot)) npx(['cap', 'add', platform]);

// 3. rovo changes.
if (platform === 'android') {
  const main = join(nativeRoot, 'app', 'src', 'main');
  edit(join(main, 'AndroidManifest.xml'), (s) => patchAndroidManifest(s, def));
  const activity = findFile(join(main, 'java'), 'MainActivity.java');
  if (!activity) throw new Error('MainActivity.java not found');
  edit(activity, (s) => patchMainActivity(s, def));
  edit(join(nativeRoot, 'app', 'build.gradle'), (s) => patchAppGradle(s, target));
} else {
  const appDir = join(nativeRoot, 'App', 'App');
  edit(join(appDir, 'Info.plist'), (s) => patchInfoPlist(s, def));
  edit(join(appDir, 'AppDelegate.swift'), (s) => patchAppDelegate(s, def));
  edit(join(nativeRoot, 'App', 'App.xcodeproj', 'project.pbxproj'), (s) => patchPbxproj(s, target));
}

// 4. Icons and splash screens: the app's brand mark on its icon colour (docs/brand/README.md).
// The mark is centred at 62% of the canvas so it stays inside Android's adaptive-icon safe
// zone and clear of the rounded corners iOS cuts.
const assets = join(ROOT, '.assets', app);
mkdirSync(assets, { recursive: true });
const CANVAS = 1024;
const MARK = Math.round(CANVAS * 0.62);
const mark = await sharp(join(BRAND, target.def.mark))
  .trim()
  .resize(MARK, MARK, { fit: 'contain', background: { r: 0, g: 0, b: 0, alpha: 0 } })
  .toBuffer();
await sharp({ create: { width: CANVAS, height: CANVAS, channels: 4, background: { r: 0, g: 0, b: 0, alpha: 0 } } })
  .composite([{ input: mark, gravity: 'centre' }])
  .png()
  .toFile(join(assets, 'logo.png'));
const assetArgs = [
  'capacitor-assets',
  'generate',
  `--${platform}`,
  '--assetPath',
  join('.assets', app),
  '--iconBackgroundColor',
  target.def.iconBackground,
  '--iconBackgroundColorDark',
  target.def.iconBackground,
  '--splashBackgroundColor',
  target.def.splashBackground,
  '--splashBackgroundColorDark',
  target.def.splashBackground,
  '--logoSplashScale',
  '0.6',
];
if (platform === 'android') assetArgs.push('--androidProject', join(target.nativeDir, 'android'));
else assetArgs.push('--iosProject', join(target.nativeDir, 'ios', 'App'));
npx(assetArgs);

// 5. Copy the web folder and the config into the native project, update native plugins.
npx(['cap', 'sync', platform]);

console.log(`\n✔ ${target.nativeDir}/${platform} is ready.\n`);
