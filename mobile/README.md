# rovo store apps

Android and iOS apps for the three sides of rovo, built with [Capacitor](https://capacitorjs.com):

| App | Id (default) | Opens | Native extras |
|---|---|---|---|
| **rovo** (customer) | `com.rovofood.app` | `https://app.<ROVO_DOMAIN>` | location while open (map pin), portrait |
| **rovo Partner** (restaurant) | `com.rovofood.partner` | `https://restaurant.<ROVO_DOMAIN>` | screen stays on while open, camera/photos for documents, any orientation |
| **rovo Rider** | `com.rovofood.rider` | `https://rider.<ROVO_DOMAIN>` | location while open, screen stays on while open, portrait |

Every app opens the **live web app** for its side, so sign-in cookies, security headers and each
web release work unchanged, and most changes never need a new store version. Why, and the
trade-offs: [ADR-P2-004](../docs/adr/ADR-P2-004-store-apps-capacitor-shell.md). Store accounts,
costs and forms: [STORES.md](STORES.md).

All apps also get: the brand icon and splash (from `docs/brand`), a bilingual "can't reach rovo"
screen with Try again, links to other sites, maps, phone calls and WhatsApp opening outside the
app, the Android back button going back a page, and no cloud backup of the app's data.

## How it is built

The native projects are **generated, not committed**:

```
pnpm install
node scripts/prepare.mjs <customer|restaurant|rider> <android|ios>
```

`prepare.mjs` writes `www/offline.html`, runs `cap add` into `native/<app>/<platform>` the first
time, applies the changes in `scripts/patch.mjs`, makes icons and splash screens, and runs
`cap sync`. Then:

- Android: `cd native/<app>/android && ./gradlew assembleDebug` (needs JDK 21 and the Android SDK).
- iOS: open `native/<app>/ios/App/App.xcodeproj` in Xcode, or let GitHub build it.

Environment (see `apps.mjs`):

| Variable | Meaning |
|---|---|
| `ROVO_DOMAIN` | rovo's domain, the same value the server uses. Without it, builds open a placeholder and show the "can't reach rovo" screen. |
| `ROVO_MOBILE_URL` | Open this https site instead, e.g. a test server. `http://` only with `ROVO_MOBILE_DEV=1` (a laptop on the same Wi‑Fi). |
| `ROVO_APP_ID_PREFIX` | Prefix for the app ids (default `com.rovofood`). Permanent after the first store upload. |
| `ROVO_BUILD_NUMBER` | Whole number that must grow with every store upload (GitHub uses the run number). |

The marketing version is `version` in `package.json`.

## On GitHub

`.github/workflows/mobile.yml` runs on every change to `mobile/` or `docs/brand/`:

1. typecheck and tests (`pnpm test`; the native changes are tested against Capacitor's own
   templates, so a Capacitor update that moves things fails here, not on a phone),
2. a **debug APK** for each app (Artifacts → `rovo-<app>-android-debug`; installs on any Android
   phone after allowing installs from the browser),
3. an **iOS simulator build** for each app, which proves the iPhone app compiles.

"Run workflow" with *Make signed store builds* also makes the Play bundle (`.aab`) and uploads
the iOS build to TestFlight, once the secrets in [STORES.md](STORES.md) are set.

## Things to know

- Change `capacitor.config.ts`, `apps.mjs` or `scripts/patch.mjs`, never the generated
  `native/` folders.
- After a Capacitor upgrade, try a build on a real Android phone and iPhone before releasing.
- The iOS app has no service worker (so no offline menu cache); the Android app has one.
