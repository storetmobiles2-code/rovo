# Phase 2 — Implementation Progress

> **2026-11-16: FOUNDATION COMPLETE.** See [`HANDOFF.md`](HANDOFF.md) for how to run it. Next milestone is **M1 features** (per `docs/planning/28-milestones-dependencies.md`).

| | |
|---|---|
| **Branch** | `ccr-3091d745-s0lm6o` · **PR** [#1](https://github.com/storetmobiles2-code/rovo/pull/1) |
| **Stage** | Foundation complete; feature phase (M1) next. |

## Foundation — done & verified (2026-11-16)

- **Backend builds, vets clean, 47 tests pass** (`go test -race ./...`).
- **Binary runs**: `rovo migrate up` (12 migrations, 94 app tables), `rovo seed` (idempotent; Mahabubnagar city/zone, 4 restaurants, 45 menu items, 4 riders, 18 ledger accounts, fee config with `platform_fee_paise`=0 per R59), `rovo all` → `/healthz`+`/readyz` 200.
- **15 modules** wired through the `internal/app` composition root onto the api mux (service methods are `NotImplemented` stubs — feature phase fills them).
- **OpenAPI** 6,143 lines, 218 operations; `redocly lint --config openapi/redocly.yaml` clean.
- **DevOps**: compose/caddy/tofu/actionlint/shellcheck/promtool all validate; `scripts/smoke.sh` 47/0 on the prod-like stack; incident runbook per alert.
- **Frontend**: green across 9 packages + 4 apps (172 tests), admin app 21 routes (strict CSP), R59 zero-line hiding; customer initial JS 159.7 KB gzip; i18n te complete.
- **ADRs** P2-001/002/003; `backend-guide.md`; Graphify knowledge graph.

## M1 — started (2026-11-16, branch `feat/m1-identity-geo-catalog`)

Done and covered by integration tests (real PostGIS, full middleware chain via `internal/app/apptest`):

- **Public middleware wired** on the api listener: audience-from-Host, CSRF (cross-origin + `X-Rovo-Client`), edge-origin check, principal extraction (`App.PublicMiddleware`).
- **identity**: `POST /auth/otp/request`, `/auth/otp/verify`, `/auth/refresh`, `/auth/logout` — HMAC-stored 6-digit codes, 5 attempts, resend cooldown 30/60/120/300 s, per-phone and per-IP send budgets, refresh rotation with reuse detection (15 s race window), server-side session check.
- **identity (admin, E02-S07)**: `POST /auth/admin/login` → `/auth/admin/mfa` (TOTP with replay guard, or a single-use recovery code that forces authenticator re-enrolment), setup links (`/auth/admin/setup/start`, `/setup/complete`), step-up (`/auth/admin/step-up`, 5 min), password change and authenticator re-enrolment. Per-email throttle (delay after 3 failures, 15 min lock after 10 in an hour; unknown emails throttled the same), 15 min lock after 5 second-factor failures, 2 sessions per admin, `Clear-Site-Data` on admin logout, daily job disabling staff after 60 days without a sign-in, `rovo admin bootstrap --email --name` (refused once an active ADMIN_SUPER exists; prints the link in dev/test, emails it elsewhere). `adminaudit.Record` now writes `audit_logs`; admin sign-in events are audited. Migration 00013.
- **identity (OTP abuse, E02-S03)**: risk-based bot challenge on `POST /auth/otp/request` (doc 12 RV-034): asked for past the soft per-IP (20/10 min, 100/day) or per-/24 (/48 for IPv6, 300/day) limits, for a new device sending fast, or in strict mode; hard limits at 5× (1× in strict mode). `400 CAPTCHA_FAILED` carries `captchaRequired`, provider and site key; tokens are single use. Cloudflare Turnstile adapter (`ROVO_BOTCHALLENGE=turnstile`) and a fake for dev/CI (refused in prod). Provider down: fail closed for new devices, fail open (1 send/10 min) for a device with a recent session on that phone. Failed verifies 10/hour or 20/day lock the phone for 1 h with one lock-notice SMS per 24 h. SMS budget breaker job every 5 min against the 7-day p95 (alert at 2×, strict at 4×, back below 2×), metrics on `:9090/metrics`, alerts and runbook entries. Login screen shows the challenge. Migration 00014.
- **catalog (restaurant side, E04)**: partner onboarding — `POST /partner/restaurant-applications` (DRAFT outlet placed by zone; outside every zone it falls back to the nearest city within 50 km and is flagged, else `422 OUTSIDE_SERVICE_AREA`; riders refused; 3 open applications per person), `PATCH …/{id}` (If-Match, DRAFT or CHANGES_REQUESTED), `POST …/{id}/agreement-otp` (code to the owner's own phone, same cooldown and budgets as login codes) and `POST …/{id}/submit` (agreement version + code; KYC gaps reported before the code is spent). Outlet: `GET /partner/restaurants`, `GET/PATCH /partner/restaurants/{id}` (owner, If-Match), `PUT …/operating-hours`, `open` (go-live checklist: valid FSSAI, hours, a category with 5+ available items), `close`, `pause` (15/30/60/until resumed), `resume`. Menu: `GET …/menu` (versions, inactive categories), `POST menu-categories`, `POST/PATCH/DELETE menu-items` (If-Match per item), `POST …/availability` (any staff; until ≤ 7 days), `POST addon-groups`. Rules: owner-only profile and hours, staff need `MENU_EDIT` for menu edits, pure-veg outlets list veg only, veg items cannot carry non-veg add-ons, alcohol/tobacco terms refused, outsiders get 404. Admin review: `GET /admin/restaurant-applications`, `GET /admin/restaurants` (status, q, city scope, cursor), `GET/PATCH /admin/restaurants/{id}` (radius, zone), `approve` (step-up; grants RESTAURANT_OWNER, outlet stays closed), `request-changes`, `reject`, `suspend` (step-up), `reinstate` (step-up); every decision audited. Migration 00015.
- **users**: `GET /me`, `PATCH /me`.
- **uploads and KYC (E04-S02)**: S3-compatible blob adapter written on the standard library (SigV4 presigned PUT/GET signing the exact size and type; path style for MinIO, virtual-host style for AWS; `ROVO_S3_PRESIGN_ENDPOINT` for a browser-facing host), chosen when `ROVO_S3_ENDPOINT` is set (required in prod). `POST /uploads` (menu image, logo, cover; outlet images on the restaurant host only), `POST /kyc/uploads` (restaurant and rider hosts; JPEG/PNG into the private KYC bucket), `POST /uploads/{id}/complete` (size, optional sha256, magic bytes and decoded dimensions checked; refused files deleted with `422 UPLOAD_REJECTED` and a reason; KYC images re-encoded, which strips EXIF/GPS and trailing data). `GET/POST /partner/restaurant-applications/{id}/documents` (owner; doc number encrypted, last four shown; same type replaces the earlier one). Submit needs FSSAI licence, PAN, bank proof and an outlet photo; approval needs them approved. `GET /admin/kyc/{id}/view` (step-up, audited, no-store, sandbox CSP; ops in city scope and super see all, finance bank proof only, support none) and `POST /admin/kyc/{id}/decision` (reason required to reject, audited); admin restaurant detail lists `kycDocuments`. Migration 00016.
- **geo**: `GET /public/cities`, `/public/serviceability`, `/public/localities`; canonical haversine + road factor in `internal/platform/geo`; fee slab and ETA lookup from `fee_configs`.
- **catalog (read side)**: `GET /public/cuisines`, `/public/restaurants` (filters, sort, signed cursor), `/public/restaurants/{id}`, `/public/restaurants/{id}/menu` (ETag), `/public/search`.

Not done yet in M1: admin console screens for setup, step-up and re-enrolment, admin invites and role management (E02-S08), the full breached-password list, rider KYC filing and review, WebP KYC images and image variants, a sweep for abandoned uploads, the browser route to MinIO in the prod compose file, commission plans (E06-S05), staff invites, order-receiver devices and heartbeat, menu variants and add-on edits, partner notifications, Idempotency-Key enforcement, menu images on items and cards (cards return `image: null`), `/config/client`, `/public/offers`, waitlist and leads, `GET /stream`, cart quote, the audit log viewer, OpenAPI contract tests against these handlers, and all frontend screens.

Toolchain: Go bumped to **1.26.12** and `golang.org/x/net` to v0.64.0 (govulncheck was failing CI on Go 1.25.0 stdlib advisories); golangci-lint pinned to v2.15.0 to match.

## Known small items (not blocking; fold into feature phase)

- River workers should stop before the pgx pool closes on shutdown (benign "pool is closed" log lines during drain).
- CI/Makefile run `redocly lint` without `--config`, so they show ~6 residual warnings (accepted in `.redocly.lint-ignore.yaml`) — add the flag.
- Placeholder contacts `security@rovo.example`, `conduct@rovo.example` need real addresses before public launch.
- Docker image builds unverified *in this sandbox* (proxy CA untrusted inside build) — should build in normal CI.
- Seed: admin TOTP needs `ROVO_FIELD_ENCRYPTION_KEY` set (else sealed with an ephemeral key); demo customers/historical orders/notification templates not seeded.

## Next: feature phase (see `docs/planning/28` milestones, `27` backlog)

Implement module logic + handlers + jobs behind the OpenAPI contract, milestone by milestone: **M1** identity/geo/catalog/discovery → **M2** ordering+cart/quote+COD → **M3** dispatch+delivery (decide OQ-34 batching/`trips` first) → **M4** payments+ledger+settlement → **M5** admin/ops+notifications+reviews+hardening → QA golden flow + reviews + release. Apply auth/audience middleware to the public mux and mount `GET /stream` early in M1.
