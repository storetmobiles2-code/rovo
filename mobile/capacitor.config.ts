// SPDX-License-Identifier: Apache-2.0
//
// One config for the three store apps; ROVO_MOBILE_APP picks which (see apps.mjs and README.md).
// The native projects are generated per app into native/<app>/ by scripts/prepare.mjs.
import type { CapacitorConfig } from '@capacitor/cli';
import { readFileSync } from 'node:fs';
import { resolveApp } from './apps.mjs';

const { version } = JSON.parse(readFileSync(new URL('./package.json', import.meta.url), 'utf8')) as {
  version: string;
};
const target = resolveApp(process.env, version);

const config: CapacitorConfig = {
  appId: target.appId,
  appName: target.def.name,
  // Only the "can't connect" page lives in the app; everything else loads from the site.
  webDir: 'www',
  server: {
    // The app opens the live rovo site for this side. The web apps sign in with same-site
    // cookies on their own origin (doc 12), so they must run on that origin, not from files
    // packed into the app. Links to any other site open outside the app.
    url: target.url,
    cleartext: target.cleartext,
    errorPath: 'offline.html',
  },
  android: {
    path: `${target.nativeDir}/android`,
    appendUserAgent: `rovo-app/${target.app}@${target.version}`,
  },
  ios: {
    path: `${target.nativeDir}/ios`,
    appendUserAgent: `rovo-app/${target.app}@${target.version}`,
    // The web apps pad for the status bar and home indicator themselves (viewport-fit=cover).
    contentInset: 'never',
    limitsNavigationsToAppBoundDomains: false,
  },
  plugins: {
    SplashScreen: {
      launchShowDuration: 1200,
      launchAutoHide: true,
      backgroundColor: target.def.splashBackground,
      showSpinner: false,
    },
    SystemBars: {
      insetsHandling: 'native',
    },
  },
};

export default config;
