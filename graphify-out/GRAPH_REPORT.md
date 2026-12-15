# Graph Report - rovo  (2026-12-15)

## Corpus Check
- 581 files · ~629,973 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 22 file(s) not represented in the graph (top: (none) 10, .caddy 5, .ico 4)

## Summary
- 7256 nodes · 17768 edges · 401 communities (320 shown, 81 thin omitted)
- Extraction: 96% EXTRACTED · 4% INFERRED · 0% AMBIGUOUS · INFERRED: 720 edges (avg confidence: 0.86)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `b62dae0d`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- schema.d.ts
- ui/src/index.ts
- testing.T
- datetime.ts
- ref_tanstack_react_router
- 10 — Database Schema (logical + physical)
- api-client/package.json
- Ticket
- auth/package.json
- rider
- app.go
- Middleware
- 12 — Authentication & Authorisation (Auth / RBAC)
- 14 — Payment Architecture
- NewDB
- 16 — Delivery Zone & Geography Architecture
- 06 — Delivery Partner (Rider) Workflow
- web/package.json
- Env
- Export
- 18 — Mobile & PWA Strategy
- i18n/package.json
- customer/package.json
- restaurant/package.json
- rider/package.json
- apperr.go
- github.com/google/uuid.UUID
- 13 — Order & Delivery State Machines
- i18n/src/index.ts
- ref_tanstack_react_router
- 07 — Admin Console Workflow
- 05 — Restaurant Partner Workflow
- context.Context
- ui/package.json
- Bus
- 22 — Deployment Architecture
- 09 — Architecture Decision Records
- 2. Backlog by epic
- admin/package.json
- dependencies
- context.Context
- Service
- fieldErr
- cart/screen.tsx
- PasswordHasher
- Config
- obs.go
- 24 — Observability Strategy
- 2. Milestones and exit criteria
- 31 — Review Report (Red Team)
- gen-brand-assets.py
- testing/package.json
- compilerOptions
- 29 — Production Readiness Checklist (Go-Live)
- devDependencies
- 02 — V1 Scope
- 15 — Notification Architecture
- 21 — CI/CD Strategy
- 23 — Backup & Disaster Recovery
- (a) Risk register
- index.tsx
- partner.go
- compute/main.tf
- devDependencies
- devDependencies
- devDependencies
- go_pkg_github_com_google_uuid
- newIssuer
- .SetSession
- utils/package.json
- minio-init
- module.compute
- 11. Business rules (BR-*)
- web_packages_i18n_src_index_usetranslation
- 03 — User Personas
- 3.2 Module catalogue
- lib.sh
- 01 — Product Requirements Document (PRD)
- 5. Functional requirements — Customer (CUS-*)
- 8. Functional requirements — Admin (ADM-*)
- config/package.json
- check-i18n.mjs
- github.com/jackc/pgx/v5/pgxpool.Pool
- 8. Privacy and regulatory (DPDP, IT Act, CERT-In, RBI/PCI, Aadhaar) — `[LEGAL]` throughout
- 9. Security requirements checklist (testable)
- Audience
- Principal
- eslint.js
- dependencies
- devDependencies
- 26 — Repository Structure
- network/main.tf
- 4. Tokens, sessions, cookies, CSRF, CORS, SSE
- vite.ts
- Deps
- module.compute
- 00 — Planning Baseline (Lead Architect Brief)
- 04 — Customer Journey (End-to-End UX)
- tokens.ts
- 6. Focused mitigation designs
- 12. Performance and load tests
- customer/src/sw.ts
- dependencies
- dependencies
- dependencies
- dependencies
- environment
- rovo — Session Handoff
- 1. Conventions
- turnstile.go
- 20 — Testing Strategy
- Part A — Free tiers for local / CI / dev-preview / demo
- 32 — Final Plan Summary (Phase 1 close-out)
- devDependencies
- 00003_catalog.sql
- geography.test.tsx
- aws_cloudfront_distribution.this
- shell/package.json
- 08 — System Architecture
- 00008_ledger.sql
- 5. Threat table
- Part B — Production cloud comparison (staging + production)
- users
- index.tsx
- 10. Non-functional requirements (NFR-*)
- 12. Regulatory requirements (LEG-*) [LEGAL]
- 19 — Security Threat Model (STRIDE), Security Requirements & Incident Response
- geography/api.ts
- NotFound
- 14. Service-by-service comparison (India regions)
- PROMPT — rovo Phase 2: implement V1
- exports
- Phase 2 — Implementation Charter (binding for all implementation agents)
- rovo — System Knowledge Graph
- PasswordHasher
- 1. UX principles (apply to all rovo apps: customer, restaurant, rider, admin — R14)
- 15. Cost estimates (on-demand, excl. GST; ₹95/USD) — single source of cost (R46)
- image.ts
- pricing/module.go
- NotImplemented
- catalog
- Runbook: Incident response
- rovo brand assets
- Backend guide
- 8. Checkout and payment
- 5. Key runtime sequences
- 4. Go unit tests
- 10. Capacity model (reference only — the load model is owned by doc 20)
- Metrics
- customer/tsconfig.json
- restaurant/tsconfig.json
- rider/tsconfig.json
- New
- PostGIS image for local dev and CI
- 13. Help and support for an order (C-21)
- 9. Deployment topology and scaling path
- with
- api-client/src/index.ts
- 11. Mobile / PWA tests
- 14. Security testing
- 15. Data, migration and backup-restore testing
- 7. Contract tests
- 9. Frontend tests
- 00007_dispatch.sql
- utils/tsconfig.json
- verify-restore.sh
- scripts
- admin/tsconfig.json
- scripts
- scripts
- scripts
- auth/tsconfig.json
- shell/tsconfig.json
- testing/tsconfig.json
- ui/tsconfig.json
- auth/src/index.ts
- rovo infrastructure (OpenTofu)
- ADR-P2-001: OpenAPI is the contract; no Go server code generation in the first slice
- 4. Home / discovery (C-05)
- .Quote
- cities
- 21. CI gating, coverage, flaky tests, runtime budgets
- 8. Authorisation tests
- types.ts
- steps
- 7. CI/CD, DNS/CDN/WAF, monitoring, email
- cart/screen.tsx
- .prettierrc.json
- 6. Login (deferred) and profile
- 7. Restaurant page, customisation, cart
- 9. Order tracking (C-16)
- react
- 2. Endpoint catalogue
- .golangci.yml
- .adminAction
- 22. Definition of Done, bug severity, triage SLAs, release gates
- 3. PostgreSQL (PostGIS mandatory)
- 9. Dev / preview / demo recommendation
- tsconfig.node.json
- backup.sh
- bootstrap.sh
- dev.sh
- ADR-P2-003: Production-mode Docker Compose is the deployment target for this phase
- api-client/tsconfig.json
- devDependencies
- encoding/json.RawMessage
- i18n/tsconfig.json
- rateLimitSweepWorker
- .presign
- apptest.go
- 00009_ratings_support_notifications.sql
- 00010_admin_platform.sql
- storage/main.tf
- x-app-env
- test-integration.sh
- tf-validate.sh
- scripts
- Outbox
- Point
- jobs
- admin_handlers.go
- services
- react
- scripts
- minio-init.sh
- rovo
- knowledge-graph.sh
- restore.sh
- updates
- 6. Go integration tests
- github.com/storetmobiles2-code/rovo/backend
- github.com/storetmobiles2-code/rovo/deploy/docker/healthcheck
- 00004_pricing_promotions.sql
- Sequence
- name
- planning/README.md
- orders
- database/main.tf
- .CreateAddress
- Provider
- docker
- minio
- api
- attributes
- go
- time.Time
- worker
- prod/.terraform.lock.hcl
- staging/.terraform.lock.hcl
- terraform/versions.tf
- migrate
- time.Duration
- iam/main.tf
- index.tsx
- grafana
- caddy
- postgis
- global
- rules
- args
- options
- grafana
- global
- body
- smoke.sh
- 10. End-to-end tests
- log/slog.Logger
- postgis
- rules
- healthcheck
- services
- mailpit
- providers
- datasources
- ref_vitest
- outputs
- healthcheck
- minio-init
- mailpit
- prometheus
- minio
- groups
- 6. Functional requirements — Restaurant partner (RES-*)
- 00013_admin_auth.sql
- Competitor "paved path" review — Zomato, Swiggy, Toing
- msw.ts
- .presign
- onboarding.test.tsx
- valkey
- .checkov.yaml
- rovo
- 12. Taxes, invoices and compliance `[LEGAL]`
- contact_links
- 7. Consistency, idempotency and concurrency
- Env
- pull_request_template.md
- .Validate
- scripts
- openapi.yaml
- @radix-ui/react-slot
- observability/main.tf
- phone.ts
- 10. Ledger design (double-entry-lite)
- @radix-ui/react-visually-hidden
- @testing-library/user-event@catalog:
- @types/react@catalog:
- @types/react-dom@catalog:
- ApiError
- @rovo/auth@workspace:*
- @testing-library/react@catalog:
- workbox-cacheable-response@catalog:
- pnpm-workspace.yaml
- @rovo/auth@workspace:*
- CLAUDE.md
- .claude/CLAUDE.md
- @testing-library/react@catalog:
- workbox-cacheable-response@catalog:
- @rovo/api-client@workspace:*
- @rovo/auth@workspace:*
- @rovo/utils@workspace:*
- @testing-library/react@catalog:
- workbox-cacheable-response@catalog:
- vite@catalog:
- @testing-library/jest-dom@catalog:
- @testing-library/jest-dom@catalog:
- @types/react@catalog:
- typescript@catalog:
- vite-plugin-pwa@catalog:
- vitest@catalog:
- @typescript/native@catalog:
- workbox-routing@catalog:
- workbox-window@catalog:
- vite@catalog:
- @testing-library/jest-dom@catalog:
- @types/react@catalog:
- lucide-react@catalog:
- vite-plugin-pwa@catalog:
- vitest@catalog:
- @testing-library/jest-dom@catalog:
- workbox-routing@catalog:
- workbox-window@catalog:
- @types/react@catalog:
- @testing-library/jest-dom@catalog:
- @types/react@catalog:
- ci-ok
- vite-plugin-pwa@catalog:
- vitest@catalog:
- 4. Module boundary rules
- workbox-routing@catalog:
- workbox-window@catalog:
- Registry
- vitest@catalog:
- secrets/main.tf
- customer/src/test/render.tsx
- FakeXhr
- 18. Test data management
- 00014_otp_abuse.sql
- 5. Search (C-06)
- geometry.ts
- 20. Testability hooks required from backend and frontend
- Client
- 2. Containers (C4 level 2)
- 6. Real-time design
- money.ts
- prod/outputs.tf
- staging/outputs.tf
- 22. Definition of Done, bug severity, triage SLAs, release gates
- misc.test.ts
- 3. DDL — geo, users, identity
- 3. Components: the Go modular monolith (C4 level 3)
- 1. Conventions
- 2. Entity-relationship diagrams (by module)
- 2. Phone OTP authentication (members)
- ADR-P2-002: pgx with hand-written parameterised SQL instead of sqlc
- PersistedStore
- newOTPMetrics
- 5. DDL — quote & pricing, promotions
- 3. Routing maps
- Claims
- 16. Localisation QA and accessibility audit
- 23. Traceability
- 2. Quality goals and risk-based prioritisation
- DispatchRetryArgs
- OfferTimeoutArgs
- PostOrderSettlementArgs
- SettlementRunArgs
- AcceptLadderArgs
- AutoPreparingArgs
- PaymentTimeoutArgs
- ProcessEventArgs
- PromptArgs
- RecomputeAggregateArgs
- GenerateExportArgs
- SLACheckArgs

## God Nodes (most connected - your core abstractions)
1. `Service` - 110 edges
2. `Principal` - 92 edges
3. `Service` - 89 edges
4. `Deps` - 87 edges
5. `useApiClient()` - 63 edges
6. `users` - 56 edges
7. `Button` - 56 edges
8. `catalog` - 55 edges
9. `Service` - 50 edges
10. `with` - 47 edges

## Surprising Connections (you probably didn't know these)
- `Foundation — done & verified (2026-11-16)` --references--> `NotImplemented()`  [INFERRED]
  docs/implementation/01-progress.md → backend/internal/platform/apperr/apperr.go
- `Consequences` --references--> `DecodeJSON()`  [INFERRED]
  docs/adr/ADR-P2-001-openapi-contract-without-server-codegen.md → backend/internal/platform/httpx/respond.go
- `2.1 Public catalog and config (`/public`, `/config`)` --references--> `RestaurantDetail`  [INFERRED]
  docs/planning/11-api-specification.md → backend/internal/modules/catalog/module.go
- `10.2 Time control in E2E` --references--> `Clock`  [INFERRED]
  docs/planning/20-testing-strategy.md → backend/internal/platform/clock/clock.go
- `18.6 Deterministic clocks and IDs` --references--> `Clock`  [INFERRED]
  docs/planning/20-testing-strategy.md → backend/internal/platform/clock/clock.go

## Import Cycles
- 2-file cycle: `backend/internal/modules/identity/admin_integration_test.go -> backend/internal/modules/identity/otp_abuse_integration_test.go -> backend/internal/modules/identity/admin_integration_test.go`
- 3-file cycle: `backend/internal/app/app.go -> backend/internal/modules/identity/admin_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 3-file cycle: `backend/internal/app/app.go -> backend/internal/modules/catalog/catalog_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 3-file cycle: `backend/internal/app/app.go -> backend/internal/modules/catalog/kyc_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 3-file cycle: `backend/internal/app/app.go -> backend/internal/modules/catalog/media_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 3-file cycle: `backend/internal/app/app.go -> backend/internal/modules/catalog/partner_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 3-file cycle: `backend/internal/app/app.go -> backend/internal/modules/geo/geo_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 3-file cycle: `backend/internal/app/app.go -> backend/internal/modules/identity/identity_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 3-file cycle: `backend/internal/app/app.go -> backend/internal/modules/identity/otp_abuse_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 4-file cycle: `backend/internal/app/app.go -> backend/internal/modules/identity/admin_integration_test.go -> backend/internal/modules/identity/identity_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 4-file cycle: `backend/internal/app/app.go -> backend/internal/modules/identity/admin_integration_test.go -> backend/internal/modules/identity/otp_abuse_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 4-file cycle: `backend/internal/app/app.go -> backend/internal/modules/catalog/handlers.go -> backend/internal/modules/geo/geo_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 4-file cycle: `backend/internal/app/app.go -> backend/internal/modules/catalog/module.go -> backend/internal/modules/geo/geo_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 4-file cycle: `backend/internal/app/app.go -> backend/internal/modules/catalog/partner.go -> backend/internal/modules/identity/admin_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 4-file cycle: `backend/internal/app/app.go -> backend/internal/modules/catalog/partner.go -> backend/internal/modules/geo/geo_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 4-file cycle: `backend/internal/app/app.go -> backend/internal/modules/catalog/partner.go -> backend/internal/modules/identity/identity_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 4-file cycle: `backend/internal/app/app.go -> backend/internal/modules/catalog/partner.go -> backend/internal/modules/identity/otp_abuse_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 4-file cycle: `backend/internal/app/app.go -> backend/internal/modules/identity/otp_abuse_integration_test.go -> backend/internal/modules/identity/admin_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 4-file cycle: `backend/internal/app/app.go -> backend/internal/modules/identity/otp_abuse_integration_test.go -> backend/internal/modules/identity/identity_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`
- 5-file cycle: `backend/internal/app/app.go -> backend/internal/modules/identity/admin_integration_test.go -> backend/internal/modules/identity/otp_abuse_integration_test.go -> backend/internal/modules/identity/identity_integration_test.go -> backend/internal/app/apptest/apptest.go -> backend/internal/app/app.go`

## Communities (401 total, 81 thin omitted)

### Community 0 - "schema.d.ts"
Cohesion: 0.02
Nodes (117): RFC-7946, $defs, HeaderETag, HeaderIdempotentReplayed, HeaderLocation, HeaderRateLimit, HeaderRetryAfter, operations (+109 more)

### Community 1 - "ui/src/index.ts"
Cohesion: 0.04
Nodes (97): ConfirmDialog(), ReasonDialog(), ReasonDialogProps, ReasonValue, StepUpDialog(), Pending, StepUpCancelled, useStepUp() (+89 more)

### Community 2 - "testing.T"
Cohesion: 0.08
Nodes (38): TestVerify(), findItem(), paise(), setup(), TestAvailabilityStates(), TestCuisines(), TestDiscoverFiltersAndSort(), TestDiscoverOutsideServiceArea() (+30 more)

### Community 3 - "datetime.ts"
Cohesion: 0.26
Nodes (12): cache, DateInput, dtf(), formatDate(), formatDateTime(), formatRelative(), formatTime(), kolkataDateKey() (+4 more)

### Community 4 - "ref_tanstack_react_router"
Cohesion: 0.02
Nodes (101): App(), NotFound(), router, AddressEditScreen(), App(), Loading(), LoginRedirect(), Protected() (+93 more)

### Community 5 - "10 — Database Schema (logical + physical)"
Cohesion: 0.08
Nodes (26): ADR-005: PostgreSQL 18 + PostGIS; pgx + sqlc; goose migrations, ADR-019: UUIDv7 primary keys, 0. Decision summary, 10 — Database Schema (logical + physical), 10. DDL — ratings, support, notifications, 11. DDL — admin, platform, 12. PII classification (DPDP Act 2023 & encryption decisions), 13.1 Erasure map (DPDP, M15, RV-031) [LEGAL] (+18 more)

### Community 6 - "api-client/package.json"
Cohesion: 0.05
Nodes (50): openapi-fetch, openapi-typescript, dependencies, openapi-fetch@catalog:, @rovo/utils@workspace:*, description, devDependencies, jsdom@catalog: (+42 more)

### Community 7 - "Ticket"
Cohesion: 0.16
Nodes (21): addon(), amounts(), bill(), biryaniCart(), body(), code(), billLine, item() (+13 more)

### Community 8 - "auth/package.json"
Cohesion: 0.06
Nodes (46): dependencies, @rovo/api-client@workspace:*, @rovo/utils@workspace:*, @tanstack/react-query@catalog:, description, devDependencies, jsdom@catalog:, react@catalog: (+38 more)

### Community 9 - "rider"
Cohesion: 0.06
Nodes (35): 11.3 BR-CAN — Cancellation policy (disclosed at checkout, LEG-CP-004), ADR-009: Frontend: Vite React SPA/PWA (not Next.js), Appendix: challenges to the baseline (summary for the Lead Architect), 0. Summary of decisions, 10. Internationalisation (`packages/i18n`), 11. Images, 12. Performance budgets, 16. What we are not doing in V1 (and why) (+27 more)

### Community 10 - "app.go"
Cohesion: 0.08
Nodes (14): New(), New(), objectURL(), parseEndpoint(), TestObjectURLStyles(), TestPresignPutSignsSizeAndType(), TestStoreRequests(), TestURIEncode() (+6 more)

### Community 11 - "Middleware"
Cohesion: 0.13
Nodes (19): ParseAppHosts(), Authenticate(), mapTokenError(), TestOriginVerify(), TestRequireClientHeader(), TestResolveAudienceAndHelpers(), BodyLimit(), Chain() (+11 more)

### Community 12 - "12 — Authentication & Authorisation (Auth / RBAC)"
Cohesion: 0.07
Nodes (29): 0. Decision summary, 10. Sources (accessed 2026-10-04), 11. Challenges to baseline (summary; full list in report), 12 — Authentication & Authorisation (Auth / RBAC), 1.1 Entities, 1.2 Roles and scopes, 1.3 Can a person be both customer and rider on one phone? (decision), 1.4 Phone-number recycling (India-specific risk) (+21 more)

### Community 13 - "14 — Payment Architecture"
Cohesion: 0.07
Nodes (28): 11.1 Sequence, 11.2 Rules, 11.3 Customer pays COD by UPI at the door — **deferred to V1.1 (scope cut C19)**, 11. COD flows, 13. Commission and fee computation (quote engine), 14. COD risk controls, 14 — Payment Architecture, 15. Refunds (+20 more)

### Community 14 - "NewDB"
Cohesion: 0.14
Nodes (24): checkImage(), reencode(), sniff(), JPEGWithEXIF(), PNG(), TestCheckImage(), testImage(), TestReencodeStripsMetadataAndTrailingData() (+16 more)

### Community 15 - "16 — Delivery Zone & Geography Architecture"
Cohesion: 0.05
Nodes (36): 0. Decision summary, 10.1 Mahabubnagar sample zone (fixture, NOT the real service area), 10.2 Fixture points and expected results, 10.3 Scenario tests, 10. Test fixtures, 11. Mahabubnagar specifics: verified vs. assumed, 12. Not doing in V1, 13. Open items (+28 more)

### Community 16 - "06 — Delivery Partner (Rider) Workflow"
Cohesion: 0.06
Nodes (35): 06 — Delivery Partner (Rider) Workflow, 10.1 Earnings (D-20, D-21), 10.2 Cash-in-hand and deposit (D-22, D-23), 10.3 Delivery history (D-24), 10. Earnings, cash-in-hand, deposits, history, 11. Safety and SOS (D-30), 12. Delivery status ↔ order status map, 13. Edge cases (+27 more)

### Community 17 - "web/package.json"
Cohesion: 0.06
Nodes (37): eslint, prettier, description, devDependencies, eslint@catalog:, @eslint/js@catalog:, prettier@catalog:, @rovo/config@workspace:* (+29 more)

### Community 18 - "Env"
Cohesion: 0.26
Nodes (17): TOTPEnrolment, adminLogin(), adminMFA(), code(), resetReplayGuard(), setUpAdmin(), signIn(), TestAdminLoginFailuresAreThrottled() (+9 more)

### Community 19 - "Export"
Cohesion: 0.18
Nodes (4): App, Client, InsertOpts, InsertParam

### Community 20 - "18 — Mobile & PWA Strategy"
Cohesion: 0.06
Nodes (34): 0. Key constraints that shape product scope, 10.1 Step 1b: Trusted Web Activity (Bubblewrap) for restaurant and rider apps, 10.2 Criteria for going native (V2 triggers), 10.3 React Native (Expo) vs Flutter, 10.4 How V1 prepares for native, 10. Native path, 11. Device and browser support matrix, 12. Low-end device test plan (+26 more)

### Community 21 - "i18n/package.json"
Cohesion: 0.07
Nodes (37): i18next, react-i18next, dependencies, i18next@catalog:, react-i18next@catalog:, @rovo/utils@workspace:*, description, devDependencies (+29 more)

### Community 22 - "customer/package.json"
Cohesion: 0.17
Nodes (11): description, @rovo/testing@workspace:*, vite@catalog:, workbox-precaching@catalog:, @rovo/testing, vite, workbox-precaching, name (+3 more)

### Community 23 - "restaurant/package.json"
Cohesion: 0.17
Nodes (11): description, @rovo/testing@workspace:*, vite@catalog:, workbox-precaching@catalog:, @rovo/testing, vite, workbox-precaching, name (+3 more)

### Community 24 - "rider/package.json"
Cohesion: 0.17
Nodes (11): description, @rovo/testing@workspace:*, vite@catalog:, workbox-precaching@catalog:, @rovo/testing, vite, workbox-precaching, name (+3 more)

### Community 25 - "apperr.go"
Cohesion: 0.14
Nodes (27): principalKey, IsCode(), TestDecodeJSON(), TestRequestHash(), RequestHash(), hasJSONContentType(), trimSpace(), pauseBody (+19 more)

### Community 26 - "github.com/google/uuid.UUID"
Cohesion: 0.24
Nodes (9): NewPublisher(), NewRegistry(), Actor, Envelope, Notifier, Publisher, Registry, Subscriber (+1 more)

### Community 27 - "13 — Order & Delivery State Machines"
Cohesion: 0.06
Nodes (32): 0. Decision summary, 10. Open items, 11. Challenges / deviations recorded, 13 — Order & Delivery State Machines, 1.1 Order transition table, 1.2 Admin "on behalf" commands, 1. Order state machine, 2.1 Delivery transition table (+24 more)

### Community 28 - "i18n/src/index.ts"
Cohesion: 0.13
Nodes (25): Catalog, lazyCatalogBackend, loadCatalog(), loaders, Language, LANGUAGE_STORAGE_KEY, Namespace, SUPPORTED_LANGUAGES (+17 more)

### Community 29 - "ref_tanstack_react_router"
Cohesion: 0.03
Nodes (122): Loading(), LoginRedirect(), NotAPartner(), Protected(), Redirect(), SignedIn(), Day, DAYS (+114 more)

### Community 30 - "07 — Admin Console Workflow"
Cohesion: 0.06
Nodes (31): 07 — Admin Console Workflow, 10. Coupons (A-50, A-51), 11.1 Lifecycle, 11.2 Priority and SLAs (defaults, configurable), 11.3 Ticket workspace (A-71), 11. Disputes and tickets (A-70, A-71), 12.1 Weekly payout run, 12. Commissions and settlements (A-80 … A-83) (+23 more)

### Community 31 - "05 — Restaurant Partner Workflow"
Cohesion: 0.06
Nodes (30): 05 — Restaurant Partner Workflow, 10. Screen inventory (`restaurant` app), 11. Requirements for Backend / Frontend and challenges to the baseline, 1.1 Indicative Telugu labels (key actions) `[ASSUMPTION — native-speaker review required]`, 1. Design constraints specific to restaurants, 2. Roles and permissions (restaurant side), 3.1 Flow overview, 3.2 Lead form (P-01, public, no account needed) (+22 more)

### Community 32 - "context.Context"
Cohesion: 0.17
Nodes (11): addressBody(), code(), fieldCodes(), TestAddresses(), i18n(), ID(), localityIDs(), nullIfEmpty() (+3 more)

### Community 33 - "ui/package.json"
Cohesion: 0.20
Nodes (9): @radix-ui/react-select, @radix-ui/react-select@catalog:, description, exports, name, private, sideEffects, type (+1 more)

### Community 34 - "Bus"
Cohesion: 0.13
Nodes (6): Start(), Bus, Frame, Hub, Subscription, Writer

### Community 35 - "22 — Deployment Architecture"
Cohesion: 0.07
Nodes (28): 10. Local development (Docker Compose), 11. Dev / demo environment (local only, R24), 12. Infrastructure as Code layout (OpenTofu; Terraform-compatible), 13. Resource allocation summary, 14. Scaling path, 15. Cost (single source: `25` §15, R46), 16. Security baseline checklist (deployment-level; threat model in `19`), 1. Environments (+20 more)

### Community 36 - "09 — Architecture Decision Records"
Cohesion: 0.08
Nodes (26): 09 — Architecture Decision Records, ADR-001: Modular monolith instead of microservices, ADR-002: Go for the backend; HTTP routing with net/http ServeMux, ADR-003: REST/JSON with OpenAPI spec-first and generated code, ADR-004: No gRPC in V1, ADR-006: Asynchronous processing with River as the transactional outbox, ADR-007: Redis at launch? **No.** Managed Redis later, by configuration, ADR-008: Real-time via Server-Sent Events (+18 more)

### Community 37 - "2. Backlog by epic"
Cohesion: 0.07
Nodes (29): 2. Backlog by epic, E02 — Identity, auth & RBAC, E03 — Geo: cities, zones, localities, serviceability, E04 — Partner onboarding & KYC, E05 — Catalog & menu, E06 — Pricing, quote engine, tax & coupons, E07 — Ordering & order state machine, E08 — Payments (+21 more)

### Community 38 - "admin/package.json"
Cohesion: 0.20
Nodes (9): @rovo/auth@workspace:*, @tanstack/react-router@catalog:, description, @rovo/auth, @tanstack/react-router, name, private, type (+1 more)

### Community 39 - "dependencies"
Cohesion: 0.13
Nodes (15): dependencies, lucide-react@catalog:, @rovo/api-client@workspace:*, @rovo/auth@workspace:*, @rovo/i18n@workspace:*, @rovo/ui@workspace:*, @rovo/utils@workspace:*, @tanstack/react-query@catalog: (+7 more)

### Community 40 - "context.Context"
Cohesion: 0.04
Nodes (38): Outcome, missingDocs(), cuisineIDs(), goLiveGaps(), missingKYC(), setCuisines(), trimmedPtr(), adminPendingTOTPAAD() (+30 more)

### Community 41 - "Service"
Cohesion: 0.04
Nodes (43): checkNote(), checkReason(), adminID(), noteOf(), writeAdmin(), nilIfBlank(), fieldErr(), restaurantID() (+35 more)

### Community 42 - "fieldErr"
Cohesion: 0.09
Nodes (30): checkImage(), cleanI18n(), applyItem(), bumpMenu(), checkItemLinks(), checkMoney(), itoa(), linkGroups() (+22 more)

### Community 43 - "cart/screen.tsx"
Cohesion: 0.04
Nodes (97): addressLine(), deliveryAddress(), MAX_ADDRESSES, useAddresses(), useDeleteAddress(), AddressEditBody(), useAddressLabel(), AddressesBody() (+89 more)

### Community 44 - "PasswordHasher"
Cohesion: 0.17
Nodes (3): service, Mount(), Mux

### Community 45 - "Config"
Cohesion: 0.05
Nodes (42): FieldKeyring, adminHost(), runAdmin(), sendSetupEmail(), main(), runMigrate(), runSeed(), runServers() (+34 more)

### Community 46 - "obs.go"
Cohesion: 0.14
Nodes (3): SetupTracing(), ctxKey, Tracing

### Community 47 - "24 — Observability Strategy"
Cohesion: 0.07
Nodes (28): 10. Alert routing & on-call (tiny team), 11. Data-volume budget (production; volumes per R45 / doc 20, requests per `25` §15.7), 12. What we are not doing in V1, 1.1 Cost comparison for production (pilot volumes from `25` §10), 1.2 CERT-In log archive (M1, R36) — compliance copy, separate from Grafana, 1. Decision: telemetry backends per environment, 24 — Observability Strategy, 2.1 Backend (Go) (+20 more)

### Community 48 - "2. Milestones and exit criteria"
Cohesion: 0.09
Nodes (22): 1. Planning assumptions (state them, then challenge them at M0 exit), 28 — Milestones & Dependencies (Phase 2), 2. Milestones and exit criteria, 3.1 Summary, 3.2 Gantt (indicative), 3.3 Team-size variants, 3. Calendar and capacity, 4.1 The path (+14 more)

### Community 49 - "31 — Review Report (Red Team)"
Cohesion: 0.09
Nodes (22): 0. Executive summary: top 10 issues, 10. Vendor lock-in and the portability ADR, 11. V1 scope creep and essential gaps, 12. Disagreements requiring Lead decision, 13.1 Scope cut list (defer to V1.1+ unless noted), 13.2 Missing items (add), 13.3 Cross-document consistency findings, 13. Scope cut list and missing items (+14 more)

### Community 50 - "gen-brand-assets.py"
Cohesion: 0.17
Nodes (11): best_font(), contain(), load_mark(), main(), make_icon(), make_logo(), rounded_bg(), save_png() (+3 more)

### Community 51 - "testing/package.json"
Cohesion: 0.05
Nodes (54): axe-core, msw, dependencies, axe-core@catalog:, jsdom@catalog:, msw@catalog:, @rovo/api-client@workspace:*, @rovo/i18n@workspace:* (+46 more)

### Community 52 - "compilerOptions"
Cohesion: 0.05
Nodes (38): compilerOptions, allowImportingTsExtensions, esModuleInterop, exactOptionalPropertyTypes, forceConsistentCasingInFileNames, isolatedModules, lib, module (+30 more)

### Community 53 - "29 — Production Readiness Checklist (Go-Live)"
Cohesion: 0.10
Nodes (21): 0. How to use, 10. Resilience tests, 11. Mobile / PWA device matrix, 12. Accessibility & i18n, 13. Support processes, 14. Rollback plan, 15. Go/No-Go decision procedure, 16.1 Launch day (public launch, target Monday 2027-11-08) (+13 more)

### Community 54 - "devDependencies"
Cohesion: 0.13
Nodes (15): devDependencies, @rovo/config@workspace:*, @rovo/testing@workspace:*, @testing-library/react@catalog:, @testing-library/user-event@catalog:, @types/react@catalog:, @types/react-dom@catalog:, vitest@catalog: (+7 more)

### Community 55 - "02 — V1 Scope"
Cohesion: 0.10
Nodes (20): 02 — V1 Scope, 1.1 Capability map (P0 = launch blocker), 1.2 P1 items committed to V1 (built before launch), 1.3 Golden-flow coverage check, 1. In scope for V1, 2.1 Mandatory deferrals (baseline §1), 2.2 Additional scope-creep decisions, 2.3 Accepted scope cuts from the review (31 §13.1, baseline §9) — all deferred to V1.1+ (+12 more)

### Community 56 - "15 — Notification Architecture"
Cohesion: 0.08
Nodes (26): 0. Summary, 10. Provider abstraction (Go sketch), 11. Delivery receipts and observability, 12. Failure modes, 13. Open questions, 15 — Notification Architecture, 1. Channels, 2.1 Customer (+18 more)

### Community 57 - "21 — CI/CD Strategy"
Cohesion: 0.07
Nodes (26): 10. Release process, 11. Dependency updates, 12. Branch protection (repository rulesets), 13. CI time budget, 1. Principles, 21 — CI/CD Strategy, 2. Workflow map, 3.1 Go backend (`backend/**`, `openapi/**`) (+18 more)

### Community 58 - "23 — Backup & Disaster Recovery"
Cohesion: 0.10
Nodes (20): 10. Dev/preview & local, 1. Targets, 23 — Backup & Disaster Recovery, 2. What must be protected, 3.1 Layers, 3.2 Cost, 3. PostgreSQL backup design, 4. Object storage protection (+12 more)

### Community 59 - "(a) Risk register"
Cohesion: 0.10
Nodes (20): 30 — Risks, Assumptions, Decisions & Open Questions (RAID), (a) Risk register, Architecture Decision Records (doc 09), (b) Assumptions register (significant `[ASSUMPTION]`s from docs 01–26), (c) Decisions log, (d) Unresolved decisions / open questions (deduplicated), (e) Remaining cross-document conflicts (for reconciliation by doc owners), Financial (+12 more)

### Community 60 - "index.tsx"
Cohesion: 0.09
Nodes (24): acceptLanguage(), API_BASE_URL, ApiClientOptions, headers(), FetchResultLike, idempotencyHeaders(), ifMatch(), RovoClient (+16 more)

### Community 61 - "partner.go"
Cohesion: 0.17
Nodes (7): newRecoveryCode(), normaliseRecoveryCode(), TestRecoveryCodes(), nextBreakerMode(), breakerModeValue(), TestNextBreakerMode(), BreakerState

### Community 62 - "compute/main.tf"
Cohesion: 0.07
Nodes (72): aws_appautoscaling_policy.api_cpu, aws_appautoscaling_target.api, aws_ecs_cluster_capacity_providers.this, aws_ecs_cluster.this, aws_ecs_service.api, aws_ecs_service.worker, aws_ecs_task_definition.api, aws_ecs_task_definition.migrate (+64 more)

### Community 63 - "devDependencies"
Cohesion: 0.12
Nodes (17): devDependencies, @rovo/config@workspace:*, @testing-library/user-event@catalog:, @types/react-dom@catalog:, typescript@catalog:, @typescript/native@catalog:, workbox-core@catalog:, workbox-expiration@catalog: (+9 more)

### Community 64 - "devDependencies"
Cohesion: 0.12
Nodes (17): devDependencies, @rovo/config@workspace:*, @testing-library/user-event@catalog:, @types/react-dom@catalog:, typescript@catalog:, @typescript/native@catalog:, workbox-core@catalog:, workbox-expiration@catalog: (+9 more)

### Community 65 - "devDependencies"
Cohesion: 0.12
Nodes (17): devDependencies, @rovo/config@workspace:*, @testing-library/user-event@catalog:, @types/react-dom@catalog:, typescript@catalog:, @typescript/native@catalog:, workbox-core@catalog:, workbox-expiration@catalog: (+9 more)

### Community 66 - "go_pkg_github_com_google_uuid"
Cohesion: 0.09
Nodes (17): ExecuteApprovalArgs, ExpireApprovalsArgs, TestWithinRadius(), withinRadius(), Connect(), IsCheckViolation(), isCode(), IsExclusionViolation() (+9 more)

### Community 67 - "newIssuer"
Cohesion: 0.21
Nodes (12): Keyset, newIssuer(), TestJWTRejectsForgeries(), TestJWTRoundTrip(), TestKeyRotationVerifiesPrevious(), NewIssuer(), KID(), NewKeyset() (+4 more)

### Community 68 - ".SetSession"
Cohesion: 0.35
Nodes (4): Cookies, TestCookies(), maxAge(), sameSite()

### Community 69 - "utils/package.json"
Cohesion: 0.12
Nodes (19): description, devDependencies, @rovo/config@workspace:*, typescript@catalog:, @typescript/native@catalog:, vitest@catalog:, exports, @rovo/config (+11 more)

### Community 70 - "minio-init"
Cohesion: 0.22
Nodes (9): minio, condition, depends_on, entrypoint, image, networks, restart, volumes (+1 more)

### Community 71 - "module.compute"
Cohesion: 0.17
Nodes (29): local.app_environment, local.app_hosts, local.name_prefix, local.tags, module.compute, module.database, module.edge, module.iam (+21 more)

### Community 72 - "11. Business rules (BR-*)"
Cohesion: 0.12
Nodes (16): 11.10 BR-COUP — Coupons and stacking, 11.11 BR-CONT — Contact & privacy rules (V1 without masked calling), 11.12 BR-OTP — Delivery OTP, 11.13 BR-RES — Restaurant operating rules, 11.14 BR-PAYOUT — Payout cycles, 11.15 BR-MENU — Menu & dietary rules, 11.15a BR-COST — Running cost as a business line item, 11.1 BR-FEE — Customer-facing fees and pricing (+8 more)

### Community 73 - "web_packages_i18n_src_index_usetranslation"
Cohesion: 0.09
Nodes (27): ZonesRoute(), Loading(), LoginRedirect(), Protected(), RequireScreenRole(), ConsoleFrame(), ICONS, isActive() (+19 more)

### Community 74 - "03 — User Personas"
Cohesion: 0.12
Nodes (15): 03 — User Personas, Anti-personas (we do not design V1 for), Cross-persona summary, Device & connectivity matrix (feeds doc 18 device lab and doc 20 test matrix), P1 — Sravani, the budget-conscious student, P2 — Ravi & Lakshmi, the working family ordering dinner, P3 — Narasimha Reddy, elderly, Telugu-first, less tech-savvy, P4 — Venkatesh, small family restaurant owner, shared phone (+7 more)

### Community 75 - "3.2 Module catalogue"
Cohesion: 0.12
Nodes (16): 3.2 Module catalogue, admin & audit, catalog (restaurants, menus), dispatch (delivery), geo (cities, zones, localities, serviceability), identity (auth), ledger & settlement, notifications (+8 more)

### Community 76 - "lib.sh"
Cohesion: 0.19
Nodes (10): compose_pg_container(), default_postgres_image(), die(), fail(), need(), _pg_run(), pg_tool(), pg_tool_nodb() (+2 more)

### Community 77 - "01 — Product Requirements Document (PRD)"
Cohesion: 0.07
Nodes (29): 01 — Product Requirements Document (PRD), 13. Open questions, 14. Sources (accessed 2026-10-04), 1. Vision, 2.1 Market context, 2.2 Problems we solve, 2. Problem statement — Mahabubnagar, 3.1 Goals (V1) (+21 more)

### Community 78 - "5. Functional requirements — Customer (CUS-*)"
Cohesion: 0.14
Nodes (14): 5.10 CUS-TRK — Order tracking and status, 5.11 CUS-HIST — Order history and reorder, 5.12 CUS-RATE — Ratings and reviews, 5.13 CUS-COUP — Coupons and offers, 5.14 CUS-SUPP — Support and help for an order, 5.1 CUS-AUTH — Registration, login, profile, account, 5.3 CUS-DISC — Restaurant discovery, 5.4 CUS-SRCH — Search, filters, categories (+6 more)

### Community 79 - "8. Functional requirements — Admin (ADM-*)"
Cohesion: 0.13
Nodes (15): 8.10 ADM-RPT — Reports and CSV export [view per role], 8.11 ADM-AUDIT — Audit logs [view: S; F for money events], 8.12 ADM-ZONE — Zones and fees configuration [act: S/O; F for fee changes], 8.13 ADM-PAYO — Payouts and settlement [act: F/S], 8.14 ADM-CFG / ADM-CONT — Platform configuration and content, 8.1 ADM-AUTH — Admin access, 8.2 ADM-DASH — Dashboard, 8.3 ADM-USER — Users (customers) [view: all; act: S/O/Sp] (+7 more)

### Community 80 - "config/package.json"
Cohesion: 0.10
Nodes (26): eslint-plugin-jsx-a11y, eslint-plugin-react-refresh, @fontsource/noto-sans-telugu, tailwindcss, @tailwindcss/vite, @vitejs/plugin-react, workbox-build, dependencies (+18 more)

### Community 81 - "check-i18n.mjs"
Cohesion: 0.10
Nodes (14): html, bin, out, pkg, placeholder, real, checkCatalogs(), flatten() (+6 more)

### Community 82 - "github.com/jackc/pgx/v5/pgxpool.Pool"
Cohesion: 0.33
Nodes (4): New(), New(), Checker, Config

### Community 83 - "8. Privacy and regulatory (DPDP, IT Act, CERT-In, RBI/PCI, Aadhaar) — `[LEGAL]` throughout"
Cohesion: 0.14
Nodes (14): 8.10 CERT-In Directions (28 Apr 2022), 8.11 RBI Payment Aggregator directions and card data, 8.12 PCI-DSS scope minimisation, 8.13 Aadhaar, 8.1 DPDP Act 2023 and DPDP Rules 2025: status as of 2026-10-04, 8.2 DPDP obligations → rovo design, 8.3 Notice and consent UX (for 04/05/06), 8.4 Data-principal rights workflows (+6 more)

### Community 84 - "9. Security requirements checklist (testable)"
Cohesion: 0.14
Nodes (14): 9.10 Privacy and compliance, 9.11 Incident readiness, 9.12 Cloud platform (added for 00 §4a), 9.13 Added in v1.1, 9.1 Authentication (OTP and admin), 9.2 Sessions, tokens, CSRF, CORS, SSE, 9.3 Authorisation, 9.4 Web and content security (+6 more)

### Community 85 - "Audience"
Cohesion: 0.06
Nodes (31): otpSender, Audience, Issuer, Role, TokenInput, cooldownFor(), memberAudience(), newOTPCode() (+23 more)

### Community 86 - "Principal"
Cohesion: 0.06
Nodes (47): FieldError, Principal, reviewer(), kycViewer(), applyLocality(), change(), checkI18n(), checkText() (+39 more)

### Community 87 - "eslint.js"
Cohesion: 0.20
Nodes (7): eslint-plugin-react-hooks, globals, typescript-eslint, rovoEslintConfig(), eslint-plugin-react-hooks@catalog:, globals@catalog:, typescript-eslint@catalog:

### Community 88 - "dependencies"
Cohesion: 0.11
Nodes (19): clsx, @radix-ui/react-checkbox, @radix-ui/react-dialog, @radix-ui/react-radio-group, @radix-ui/react-switch, @radix-ui/react-toast, dependencies, clsx@catalog: (+11 more)

### Community 89 - "devDependencies"
Cohesion: 0.11
Nodes (19): devDependencies, jsdom@catalog:, @rovo/config@workspace:*, @rovo/testing@workspace:*, @testing-library/react@catalog:, @testing-library/user-event@catalog:, @types/react-dom@catalog:, typescript@catalog: (+11 more)

### Community 90 - "26 — Repository Structure"
Cohesion: 0.11
Nodes (17): 10. Community and governance files to create in Phase 2, 11. CI path filters (summary for doc 21), 12. Open items, 1.1 `backend/` (Go module), 1.2 `openapi/`, 1.3 `web/` (pnpm workspace; structure from doc 17 §2), 1.4 `deploy/`, 1.5 `tools/` and `scripts/` (+9 more)

### Community 91 - "network/main.tf"
Cohesion: 0.14
Nodes (41): aws_eip.nat, aws_flow_log.all, aws_internet_gateway.this, aws_nat_gateway.this, aws_route.app_nat, aws_route.public_igw, aws_route_table.app, aws_route_table_association.app (+33 more)

### Community 92 - "4. Tokens, sessions, cookies, CSRF, CORS, SSE"
Cohesion: 0.18
Nodes (11): 4.10 Signing-key management and rotation, 4.1 Host topology (decision AUTH-D03, refines P7), 4.2 Access token (JWT), 4.3 Refresh tokens: rotation and reuse detection, 4.4 Cookies, 4.5 CSRF strategy (AUTH-D06), 4.6 CORS policy, 4.7 SSE authentication (+3 more)

### Community 93 - "vite.ts"
Cohesion: 0.25
Nodes (4): defineRovoApp(), RovoAppName, RovoAppOptions, RovoPwaOptions

### Community 94 - "Deps"
Cohesion: 0.10
Nodes (30): Deps, Module, Register, RegisterJobs, New(), New(), New(), New() (+22 more)

### Community 95 - "module.compute"
Cohesion: 0.17
Nodes (29): local.app_environment, local.app_hosts, local.name_prefix, local.tags, module.compute, module.database, module.edge, module.network (+21 more)

### Community 96 - "00 — Planning Baseline (Lead Architect Brief)"
Cohesion: 0.10
Nodes (20): 00 — Planning Baseline (Lead Architect Brief), 1. Product framing, 2. Canonical vocabulary (use these exact names), 3. Cross-cutting conventions, 4. Provisional architecture decisions (agents may challenge), 4a. Environment & hosting strategy (USER DIRECTIVE, 2026-10-04 — overrides P17), 5. Indicative commercial defaults (all configurable per city/zone/restaurant; validate with local market), 6. Deliverable map and owners (+12 more)

### Community 97 - "04 — Customer Journey (End-to-End UX)"
Cohesion: 0.17
Nodes (11): 04 — Customer Journey (End-to-End UX), 10. Cancellation rules (UX), 11. Delivered → rating (C-17), 12. Order history and reorder (C-18, C-19), 14. Notification touchpoints, 15. Edge cases and resilience, 16. Screen inventory (customer app), 17. Requirements for Backend / Frontend / other docs (+3 more)

### Community 98 - "tokens.ts"
Cohesion: 0.31
Nodes (8): appThemeColor, channel(), contrastRatio(), contrastRules, palette, PaletteToken, relativeLuminance(), themeCss

### Community 99 - "6. Focused mitigation designs"
Cohesion: 0.17
Nodes (12): 6.10 Upload pipeline (T-54..T-58) — decision (v1.1, R38), 6.11 DoS, scraping and edge configuration (T-59..T-63), 6.1 OTP abuse (T-01..T-07), 6.2 XSS, CSP and security headers (T-24..T-30), 6.3 Server-authoritative pricing and quotes (T-31, T-32), 6.4 Coupon abuse (T-33, T-34), 6.5 Payment webhooks (T-35..T-38), 6.6 Refund fraud (T-39, T-40) (+4 more)

### Community 100 - "12. Performance and load tests"
Cohesion: 0.40
Nodes (5): 12.1 Load model — canonical (R45; this doc owns it per R48), 12.2 SLOs asserted as k6 thresholds, 12.3 k6 scenarios, 12.4 Capacity test on the managed production shape, 12. Performance and load tests

### Community 101 - "customer/src/sw.ts"
Cohesion: 0.32
Nodes (3): NEVER_CACHE, NEVER_CACHE, NEVER_CACHE

### Community 102 - "dependencies"
Cohesion: 0.13
Nodes (15): dependencies, lucide-react@catalog:, react@catalog:, react-dom@catalog:, @rovo/i18n@workspace:*, @rovo/shell@workspace:*, @rovo/ui@workspace:*, @tanstack/react-query@catalog: (+7 more)

### Community 103 - "dependencies"
Cohesion: 0.10
Nodes (21): dependencies, lucide-react@catalog:, react@catalog:, react-dom@catalog:, @rovo/api-client@workspace:*, @rovo/i18n@workspace:*, @rovo/shell@workspace:*, @rovo/ui@workspace:* (+13 more)

### Community 104 - "dependencies"
Cohesion: 0.10
Nodes (21): dependencies, lucide-react@catalog:, react@catalog:, react-dom@catalog:, @rovo/api-client@workspace:*, @rovo/i18n@workspace:*, @rovo/shell@workspace:*, @rovo/ui@workspace:* (+13 more)

### Community 105 - "dependencies"
Cohesion: 0.10
Nodes (21): dependencies, lucide-react@catalog:, react@catalog:, react-dom@catalog:, @rovo/api-client@workspace:*, @rovo/i18n@workspace:*, @rovo/shell@workspace:*, @rovo/ui@workspace:* (+13 more)

### Community 106 - "environment"
Cohesion: 0.16
Nodes (35): environment, OTEL_EXPORTER_OTLP_ENDPOINT, ROVO_ADMIN_BOOTSTRAP_PASSWORD, ROVO_APP_HOSTS, ROVO_BOTCHALLENGE, ROVO_COOKIE_SECURE, ROVO_CUSTOMER_BASE_URL, ROVO_DATABASE_URL (+27 more)

### Community 107 - "rovo — Session Handoff"
Cohesion: 0.14
Nodes (12): Foundation — done & verified (2026-11-16), Known small items (not blocking; fold into feature phase), M1 — started (2026-11-16, branch `feat/m1-identity-geo-catalog`), Next: feature phase (see `docs/planning/28` milestones, `27` backlog), Phase 2 — Implementation Progress, Environment setup for a new session (the container is ephemeral), Guardrails (do not relearn the hard way), Honest state as of this handoff (+4 more)

### Community 108 - "1. Conventions"
Cohesion: 0.08
Nodes (24): 11 — API Specification (REST, OpenAPI 3.1), 1.10 Rate limiting, 1.11 Localization, 1.12 Auth (detail in 12), 1.13 Versioning and deprecation, 1.14 Caching, 1.1 Hosts, audiences, prefixes, 1.2 Resource naming (+16 more)

### Community 109 - "turnstile.go"
Cohesion: 0.16
Nodes (10): New(), TestVerify(), WithEndpoint(), WithHTTPClient(), newBotChallenge(), Verifier, Verifier, Option (+2 more)

### Community 110 - "20 — Testing Strategy"
Cohesion: 0.14
Nodes (13): 13. Resilience / chaos-lite, 17. UAT, pilot, dogfooding, bug bash, 1. Decisions summary, 20 — Testing Strategy, 24. What we are deliberately not doing, 25. Open questions, 26. Challenges to the baseline, 27. Sources (+5 more)

### Community 111 - "Part A — Free tiers for local / CI / dev-preview / demo"
Cohesion: 0.18
Nodes (11): 11. Sources (all accessed 2026-10-04), 12. Why free tiers are not acceptable for production (risk summary), 1. Requirements recap (from baseline), 2.1 Comparison table, 2.2 Low-cost paid VM reference (preview fallback only), 2. Backend compute, 4. Redis / cache (P6 check), 5. Object storage (+3 more)

### Community 112 - "32 — Final Plan Summary (Phase 1 close-out)"
Cohesion: 0.18
Nodes (11): 32 — Final Plan Summary (Phase 1 close-out), A. Recommended Architecture, B. Recommended Hosting Stack, C. V1 Feature List, D. Database Design Summary, E. API Summary, G. Testing Strategy, H. Deployment Strategy (+3 more)

### Community 113 - "devDependencies"
Cohesion: 0.13
Nodes (15): devDependencies, @rovo/config@workspace:*, @rovo/testing@workspace:*, @testing-library/jest-dom@catalog:, @testing-library/react@catalog:, typescript@catalog:, @typescript/native@catalog:, vitest@catalog: (+7 more)

### Community 114 - "00003_catalog.sql"
Cohesion: 0.09
Nodes (39): addon_groups, addons, cuisines, item_variants, ix_addons__group, ix_item_variants__item, ix_leads__queue, ix_menu_item_addon_groups__group (+31 more)

### Community 115 - "geography.test.tsx"
Cohesion: 0.11
Nodes (23): renderAt(), server, Fake, handlers(), locality(), problem(), record(), renderAt() (+15 more)

### Community 116 - "aws_cloudfront_distribution.this"
Cohesion: 0.12
Nodes (28): aws_cloudfront_cache_policy.api, aws_cloudfront_cache_policy.static, aws_cloudfront_distribution.this, aws_cloudfront_function.router, aws_cloudfront_origin_access_control.media, aws_cloudfront_origin_access_control.web, aws_cloudfront_origin_request_policy.api, aws_cloudfront_response_headers_policy.security (+20 more)

### Community 117 - "shell/package.json"
Cohesion: 0.22
Nodes (8): description, exports, ./runtime-config, name, private, sideEffects, type, version

### Community 118 - "08 — System Architecture"
Cohesion: 0.20
Nodes (9): 08 — System Architecture, 0. Summary (one screen), 10. Multi-city expansion path, 11. Failure modes and graceful degradation, 12. What we are explicitly *not* doing in V1 (and why), 13. Version baseline (verified 2026-10-04), 14. Open items raised by this document, 1. System context (C4 level 1) (+1 more)

### Community 119 - "00008_ledger.sql"
Cohesion: 0.12
Nodes (30): assert_journal_balanced(), cod_deposits, commission_plans, invoice_sequences, invoices, ix_cod_deposits__queue, ix_cod_deposits__rider, ix_invoices__order (+22 more)

### Community 120 - "5. Threat table"
Cohesion: 0.20
Nodes (10): 5.1 Authentication & sessions, 5.2 Authorisation & data access, 5.3 Web application & content, 5.4 Commerce, payments & fraud, 5.5 Admin & insider (application), 5.6 Uploads, storage & media, 5.7 Availability, abuse & cost, 5.8 Cloud control plane, infrastructure, data, secrets & supply chain (+2 more)

### Community 121 - "Part B — Production cloud comparison (staging + production)"
Cohesion: 0.20
Nodes (9): 0. Executive summary, 13. Production requirements (from baseline §4a), 16.1 Scoring (weights reflect §4a non-negotiables), 16.2 Decision, 16. Production recommendation, 17. Production-cloud sources (all accessed 2026-10-04), 18. Challenges to baseline, 25 — Hosting Comparison: Free Tiers (dev/preview) & Production Cloud (+1 more)

### Community 122 - "users"
Cohesion: 0.10
Nodes (37): admin_credentials, admin_recovery_codes, customer_addresses, customer_profiles, devices, enforce_user_role_rules(), erasure_requests, ix_customer_addresses__user (+29 more)

### Community 123 - "index.tsx"
Cohesion: 0.09
Nodes (23): RefreshResult, backoffDelay(), createEventStream(), clearRetry(), connect(), expire(), handleFailure(), onOnline() (+15 more)

### Community 124 - "10. Non-functional requirements (NFR-*)"
Cohesion: 0.22
Nodes (9): 10.1 NFR-PERF — Performance budgets, 10.2 NFR-AVAIL — Availability and resilience (production on managed cloud, baseline §4a), 10.3 NFR-A11Y — Accessibility (WCAG 2.2 AA), 10.4 NFR-I18N — Localisation, 10.5 NFR-PRIV — Privacy (DPDP) — see also LEG-DPDP-*, 10.6 NFR-SEC — Security (doc 12/19 own details), 10.7 NFR-AUD — Auditability, 10.8 NFR-RET — Data retention [LEGAL – retention schedule to be confirmed by counsel/CA] (+1 more)

### Community 125 - "12. Regulatory requirements (LEG-*) [LEGAL]"
Cohesion: 0.22
Nodes (9): 12.1 Food safety — FSSAI, 12.2 GST and income-tax, 12.3 Privacy — DPDP Act 2023 and DPDP Rules 2025, 12.4 Telecom — TRAI DLT, 12.5 Consumer protection — Consumer Protection Act 2019, E-Commerce Rules 2020, Dark Patterns Guidelines 2023, 12.6 Payments — RBI, 12.7 Gig & platform workers, 12.8 Other (+1 more)

### Community 126 - "19 — Security Threat Model (STRIDE), Security Requirements & Incident Response"
Cohesion: 0.08
Nodes (23): 10.1 Roles, 10.2 Severity, 10.3 Timeline, 10.4 Playbooks (written in the private ops repo before launch), 10.5 Contacts registry (fill before launch), 10. Incident response outline, 11. Top risks after mitigation (for 30), 13. Challenges to baseline (+15 more)

### Community 127 - "geography/api.ts"
Cohesion: 0.05
Nodes (40): RFC-9562, CITY_STATUSES, LocalitySave, useCities(), useInvalidate(), useLocalities(), useSaveLocality(), useSaveZone() (+32 more)

### Community 128 - "NotFound"
Cohesion: 0.07
Nodes (42): Error, adminOnly(), adminWith(), partnerOnly(), adminOnly(), adminHostOnly(), invalidCredentials(), lockedFor() (+34 more)

### Community 129 - "14. Service-by-service comparison (India regions)"
Cohesion: 0.22
Nodes (9): 14.1 Region availability & DR pairing, 14.2 Managed containers (always-on worker + SSE), 14.3 Managed PostgreSQL + PostGIS, 14.4 Cache (only when P6 triggers), 14.5 Object storage, CDN, WAF, secrets, KMS, LB, NAT, 14.6 Observability (native vs Grafana Cloud), 14.7 Startup credits (all fetched 2026-10-04), 14.8 Portability / lock-in (+1 more)

### Community 130 - "PROMPT — rovo Phase 2: implement V1"
Cohesion: 0.12
Nodes (10): 1. Read first, in this order (this is your spec), 2. Hard constraints, 33 — Phase 2 Implementation Prompt, 4. Domain rules you must implement exactly, 5. How to work, 6. Definition of done for V1 development (end of M5, local), 7. Decisions that need humans (do not block on them; use the stated default), 8. Reporting (+2 more)

### Community 131 - "exports"
Cohesion: 0.22
Nodes (9): exports, ./eslint, ./fonts.css, ./theme.css, ./tokens, ./tsconfig/base.json, ./tsconfig/node.json, ./tsconfig/react.json (+1 more)

### Community 132 - "Phase 2 — Implementation Charter (binding for all implementation agents)"
Cohesion: 0.25
Nodes (7): 1. Workflow, 2. Toolchain (pinned), 3. V1 implementation slice (what "Phase 2 done" means here), 4. Conventions, 5. Agent ownership (avoid edit collisions), 6. Deliberate implementation deviations (ADRs), Phase 2 — Implementation Charter (binding for all implementation agents)

### Community 133 - "rovo — System Knowledge Graph"
Cohesion: 0.22
Nodes (8): 1. System graph (actors → apps → API → modules → stores), 2. Modules ↔ owned tables (verified from migrations), 3. Domain‑event graph (the golden flow), 4. Order ↔ delivery state machines (reference), 5. API surface (OpenAPI tag groups → module), 6. External systems (trust boundaries), 7. Graphify (machine-queryable graph), rovo — System Knowledge Graph

### Community 134 - "PasswordHasher"
Cohesion: 0.52
Nodes (3): Argon2Params, PasswordHasher, parsePHC()

### Community 135 - "1. UX principles (apply to all rovo apps: customer, restaurant, rider, admin — R14)"
Cohesion: 0.25
Nodes (8): 1.1 Mobile-first at 360 px, 1.2 Low bandwidth and low-end devices, 1.3 Telugu typography and bilingual content, 1.4 Accessibility — WCAG 2.2 AA, 1.5 Offline and poor-network messaging, 1.6 Fee transparency (non-negotiable) `[LEGAL]`, 1.7 Tone and trust, 1. UX principles (apply to all rovo apps: customer, restaurant, rider, admin — R14)

### Community 136 - "15. Cost estimates (on-demand, excl. GST; ₹95/USD) — single source of cost (R46)"
Cohesion: 0.25
Nodes (8): 15.1 AWS production profiles (R32 / M17), 15.2 AWS: 10× growth (≈ 5,000–20,000 orders/day, ~1,000 riders, ~15k SSE connections), 15.3 GCP alternative (asia-south1), 15.4 Azure (Central India), for completeness, 15.5 Other cost lines: non-AWS, one-time, and cut items (RV-014), 15.6 Per-order cloud cost by phase (R45 volumes), 15.7 CDN request-volume model and request reduction (M13, R27), 15. Cost estimates (on-demand, excl. GST; ₹95/USD) — single source of cost (R46)

### Community 137 - "image.ts"
Cohesion: 0.19
Nodes (12): fitWithin(), ImageLimits, ImagePrepError, KYC_IMAGE_LIMITS, PreparedImage, prepareImage(), PutOptions, putWithProgress() (+4 more)

### Community 138 - "pricing/module.go"
Cohesion: 0.07
Nodes (49): Price(), taxCharges(), chargeString(), TestPriceGolden(), TestPriceInvariants(), issueMessage(), km(), Label() (+41 more)

### Community 139 - "NotImplemented"
Cohesion: 0.04
Nodes (36): NotImplemented(), Addon, ItemVariant, MenuItem, Delivery, Service, Money, Channel (+28 more)

### Community 140 - "catalog"
Cohesion: 0.04
Nodes (55): catalog, axe-core, clsx, eslint, @eslint/js, eslint-plugin-jsx-a11y, eslint-plugin-react-hooks, eslint-plugin-react-refresh (+47 more)

### Community 141 - "Runbook: Incident response"
Cohesion: 0.05
Nodes (44): After restoring real (non-synthetic) data, Alert A16 — no successful backup in 26 h, Restore a backup, Runbook: Backup & restore, Take a backup, Verify (restore drill D0), Cloud (AWS ECS/Fargate) — summary, If it goes wrong (+36 more)

### Community 142 - "rovo brand assets"
Cohesion: 0.29
Nodes (6): Accessibility rules (WCAG 2.2 AA), Colour tokens, Licensing note, Outstanding brand work, rovo brand assets, Usage

### Community 143 - "Backend guide"
Cohesion: 0.25
Nodes (7): 1. Run it, 4. Adding an endpoint, 5. Adding a job, 6. Seed data, 7. Checks, 8. Not built yet, Backend guide

### Community 144 - "8. Checkout and payment"
Cohesion: 0.29
Nodes (7): 8.1 Address add / select (C-11, C-12), 8.2 Checkout screen (C-13), 8.3 Place order and payment sequence, 8.4 Price-change handling (C-13b "What changed" sheet), 8.5 Payment failure and retry (C-14), 8.6 Order placed confirmation (C-15), 8. Checkout and payment

### Community 145 - "5. Key runtime sequences"
Cohesion: 0.29
Nodes (7): 5.1 Place order: online payment (UPI / card / netbanking), 5.2 COD order, 5.3 Restaurant accept (with the R1 accept ladder), 5.4 Dispatch offer cascade with timeout, 5.5 Pickup → delivery → settlement entries, 5.6 Refund on rejection (prepaid order), 5. Key runtime sequences

### Community 146 - "4. Go unit tests"
Cohesion: 0.29
Nodes (7): 4.1 Conventions, 4.2 Order and delivery state machines (T1), 4.3 Pricing / quote engine golden tables (T1), 4.4 Commission, rider pay, payouts (T1), 4.5 Ledger (T1), 4.6 Other T1/T2 unit areas, 4. Go unit tests

### Community 147 - "10. Capacity model (reference only — the load model is owned by doc 20)"
Cohesion: 0.29
Nodes (7): 10.1 Load assumptions [ASSUMPTION — superseded by doc 20 §12.1 / R45], 10.2 Compute, 10.3 Database size growth, 10.4 Object storage, 10.5 Backups, 10.6 Bandwidth, logs, metrics, traces, CI, 10. Capacity model (reference only — the load model is owned by doc 20)

### Community 149 - "customer/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, lib, types, extends, include, @rovo/config/tsconfig/react.json

### Community 150 - "restaurant/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, lib, types, extends, include, @rovo/config/tsconfig/react.json

### Community 151 - "rider/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, lib, types, extends, include, @rovo/config/tsconfig/react.json

### Community 152 - "New"
Cohesion: 0.18
Nodes (23): New(), otpRequest(), TestBlockedAccountCannotLogIn(), TestLogoutRevokesSession(), TestOTPChallengeIsBoundToAudience(), TestOTPLoginCreatesCustomerSession(), TestOTPRequestValidation(), TestOTPResendCooldown() (+15 more)

### Community 153 - "PostGIS image for local dev and CI"
Cohesion: 0.33
Nodes (5): Alternative considered: build our own, Decision: `imresamu/postgis` for multi-arch, official on amd64, How it is selected, PostGIS image for local dev and CI, The problem: the official image is amd64-only

### Community 154 - "13. Help and support for an order (C-21)"
Cohesion: 0.33
Nodes (6): 13.1 Entry points, 13.2 Order-specific issue tree (self-serve first), 13.3 Refund messaging (standard block), 13.4 Ticket UI (C-22), 13.5 Ops-assisted phone ordering (P1, M8; 01 ADM-ORD-011), 13. Help and support for an order (C-21)

### Community 155 - "9. Deployment topology and scaling path"
Cohesion: 0.33
Nodes (6): 9.1 Local and CI, 9.2 Production at launch: two IaC profiles (R32), 9.3 Scale horizontally (same architecture), 9.4 Scale the data tier, 9.5 Selective extraction (only if needed), 9. Deployment topology and scaling path

### Community 156 - "with"
Cohesion: 0.05
Nodes (41): with, build-args, cache, cache-dependency-path, cache-from, cache-to, context, directory (+33 more)

### Community 157 - "api-client/src/index.ts"
Cohesion: 0.08
Nodes (29): ListFilter, ListKind, RESTAURANT_STATUSES, RestaurantAction, useAdminRestaurant(), useKycDecision(), useKycImage(), useRestaurantAction() (+21 more)

### Community 158 - "11. Mobile / PWA tests"
Cohesion: 0.33
Nodes (6): 11.1 Emulated low-end device profiles (Playwright + Chromium CDP), 11.2 Offline and flaky-network behaviour, 11.3 Service-worker update flow, 11.4 Web Push, 11.5 Real-device smoke checklist (pre-release, manual, ~45 min per device), 11. Mobile / PWA tests

### Community 159 - "14. Security testing"
Cohesion: 0.33
Nodes (6): 14.1 OWASP ASVS 5.0 Level 2 mapping, 14.2 Automated scanning in CI, 14.3 Authorisation, 14.4 Rate-limit tests, 14.5 Webhook replay and spoofing, 14. Security testing

### Community 160 - "15. Data, migration and backup-restore testing"
Cohesion: 0.33
Nodes (6): 15.1 Migrations (goose), 15.2 Data integrity checks, 15.3 Backup restore verification (R50: weekly automated, monthly manual drill), 15.4 Erasure map tests (M15, RV-031) `[LEGAL]`, 15.5 CERT-In log archive verification (M1), 15. Data, migration and backup-restore testing

### Community 161 - "7. Contract tests"
Cohesion: 0.33
Nodes (6): 7.1 OpenAPI as the enforced contract, 7.2 Provider adapter architecture for testability, 7.3 Payment webhook contract tests, 7.4 OTP / SMS / push provider contracts, 7.5 Golden documents and PA files (M14, RV-063, RV-066), 7. Contract tests

### Community 162 - "9. Frontend tests"
Cohesion: 0.33
Nodes (6): 9.1 Unit / component (Vitest + Testing Library), 9.2 API mocking (MSW), 9.3 i18n completeness, 9.4 Accessibility (automated part), 9.5 Visual regression (decision), 9. Frontend tests

### Community 163 - "00007_dispatch.sql"
Cohesion: 0.14
Nodes (28): contact_tap_log, deliveries, delivery_offers, delivery_status_history, ix_contact_tap_log__delivery, ix_deliveries__dispatch_queue, ix_deliveries__rider_history, ix_deliveries__undeliverable (+20 more)

### Community 164 - "utils/tsconfig.json"
Cohesion: 0.33
Nodes (5): @rovo/config/tsconfig/base.json, compilerOptions, lib, extends, include

### Community 165 - "verify-restore.sh"
Cohesion: 0.47
Nodes (4): check_fail(), meta_get(), PG_CONTAINER, verify-restore.sh script

### Community 166 - "scripts"
Cohesion: 0.33
Nodes (6): scripts, build, dev, preview, test, typecheck

### Community 167 - "admin/tsconfig.json"
Cohesion: 0.33
Nodes (5): compilerOptions, types, extends, include, @rovo/config/tsconfig/react.json

### Community 168 - "scripts"
Cohesion: 0.33
Nodes (6): scripts, build, dev, preview, test, typecheck

### Community 169 - "scripts"
Cohesion: 0.33
Nodes (6): scripts, build, dev, preview, test, typecheck

### Community 170 - "scripts"
Cohesion: 0.33
Nodes (6): scripts, build, dev, preview, test, typecheck

### Community 171 - "auth/tsconfig.json"
Cohesion: 0.33
Nodes (5): compilerOptions, types, extends, include, @rovo/config/tsconfig/react.json

### Community 172 - "shell/tsconfig.json"
Cohesion: 0.33
Nodes (5): compilerOptions, types, extends, include, @rovo/config/tsconfig/react.json

### Community 173 - "testing/tsconfig.json"
Cohesion: 0.33
Nodes (5): compilerOptions, types, extends, include, @rovo/config/tsconfig/react.json

### Community 174 - "ui/tsconfig.json"
Cohesion: 0.33
Nodes (5): compilerOptions, types, extends, include, @rovo/config/tsconfig/react.json

### Community 175 - "auth/src/index.ts"
Cohesion: 0.06
Nodes (49): LoginScreen(), AppId, unwrap(), isApiError(), ListFilters, qk, RestaurantFilters, ApiClientContext (+41 more)

### Community 176 - "rovo infrastructure (OpenTofu)"
Cohesion: 0.40
Nodes (4): Applying later (M6, when AWS exists), Layout, rovo infrastructure (OpenTofu), Validate (never apply)

### Community 177 - "ADR-P2-001: OpenAPI is the contract; no Go server code generation in the first slice"
Cohesion: 0.29
Nodes (6): ADR-P2-001: OpenAPI is the contract; no Go server code generation in the first slice, Consequences, Context, Decision, Lint policy, Revisit when

### Community 178 - "4. Home / discovery (C-05)"
Cohesion: 0.40
Nodes (5): 4.1 Layout (top → bottom at 360 px), 4.2 Sort options, 4.3 Filters, 4.4 Restaurant availability states in lists, 4. Home / discovery (C-05)

### Community 179 - ".Quote"
Cohesion: 0.12
Nodes (10): jsonRaw(), deref(), canonicalInput(), couponPattern(), service_(), validate(), Unavailable(), StraightM() (+2 more)

### Community 180 - "cities"
Cohesion: 0.17
Nodes (25): ix_pa_settlement_lines__entity, ix_pa_settlement_lines__unmatched, ix_payment_events__payment, ix_payments__order, ix_payments__pending, ix_recon_exceptions__queue, ix_refunds__open, ix_refunds__order (+17 more)

### Community 181 - "21. CI gating, coverage, flaky tests, runtime budgets"
Cohesion: 0.40
Nodes (5): 21.1 What runs when, 21.2 Coverage targets (measured, gated by module), 21.3 Runtime budgets and how we keep them, 21.4 Flaky-test policy, 21. CI gating, coverage, flaky tests, runtime budgets

### Community 182 - "8. Authorisation tests"
Cohesion: 0.40
Nodes (5): 8.1 Generated role × operation matrix, 8.2 IDOR suites per resource (hand-written, T1), 8.3 Session and token tests, 8.4 Maker-checker and audit tests (doc 12 §5.5, §5.7), 8. Authorisation tests

### Community 183 - "types.ts"
Cohesion: 0.04
Nodes (56): components, Addon, AddonGroup, Address, AddressInput, AdminCity, AdminLocality, AdminRestaurant (+48 more)

### Community 184 - "steps"
Cohesion: 0.05
Nodes (37): name, permissions, runs-on, steps, strategy, concurrency, cancel-in-progress, group (+29 more)

### Community 185 - "7. CI/CD, DNS/CDN/WAF, monitoring, email"
Cohesion: 0.40
Nodes (5): 7.1 CI/CD and registry, 7.2 DNS / CDN / WAF / Zero-Trust (Cloudflare Free), 7.3 Observability & alerting, 7.4 Transactional email (brief, Solution Architect owns `15`), 7. CI/CD, DNS/CDN/WAF, monitoring, email

### Community 186 - "cart/screen.tsx"
Cohesion: 0.07
Nodes (32): useSaveAddress(), AddressForm(), check(), locateMe(), serverErrors(), submit(), AddressNewScreen(), Errors (+24 more)

### Community 187 - ".prettierrc.json"
Cohesion: 0.40
Nodes (4): printWidth, semi, singleQuote, trailingComma

### Community 188 - "6. Login (deferred) and profile"
Cohesion: 0.50
Nodes (4): 6.1 Phone + OTP (C-08, C-09), 6.2 Guest cart merge, 6.3 Profile (C-20), 6. Login (deferred) and profile

### Community 189 - "7. Restaurant page, customisation, cart"
Cohesion: 0.50
Nodes (4): 7.1 Restaurant page (C-07), 7.2 Item customisation sheet (C-07a), 7.3 Cart (C-10), 7. Restaurant page, customisation, cart

### Community 190 - "9. Order tracking (C-16)"
Cohesion: 0.50
Nodes (4): 9.1 Layout, 9.2 What the customer sees for each status combination, 9.3 Tracking flow (customer-visible milestones), 9. Order tracking (C-16)

### Community 191 - "react"
Cohesion: 0.29
Nodes (7): react@catalog:, react-dom@catalog:, react, react-dom, peerDependencies, react@^19.0.0, react-dom@^19.0.0

### Community 192 - "2. Endpoint catalogue"
Cohesion: 0.12
Nodes (15): 2.1 Public catalog and config (`/public`, `/config`), 2.2 Auth, session, me (`/auth`, `/me`), aligned with 12 §7, 2.3 Customer, 2.4 Restaurant partner (`/partner/…`, partner host), 2.5 Rider (`/rider/…`, `rider.` host), 2.6 Admin (`/admin/…`, admin host; every list is filtered by the caller's city scope), 2.7 Webhooks (`api.` host only), 2.8 Real-time (SSE) (+7 more)

### Community 193 - ".golangci.yml"
Cohesion: 0.33
Nodes (5): linters, settings, staticcheck, checks, version

### Community 194 - ".adminAction"
Cohesion: 0.29
Nodes (7): 15.1 Environments, origins and same-origin API (decision F4; follows `00` §4a and doc 12 AUTH-D03), 15.2 Configuration, 15.3 Build outputs, 15.4 Cache headers, 15.5 SPA fallback, 15.6 Security headers (per app; admin strictest), 15. Environment config, build and deploy outputs

### Community 195 - "22. Definition of Done, bug severity, triage SLAs, release gates"
Cohesion: 0.33
Nodes (6): 13.1 Accessibility (WCAG 2.2 AA), 13.2 Analytics (privacy-friendly, DPDP), 13.3 Error tracking, 13.4 Feature flags and remote config, 13.5 Testing hooks, 13. Accessibility, analytics, error tracking, feature flags, testing hooks

### Community 196 - "3. PostgreSQL (PostGIS mandatory)"
Cohesion: 0.50
Nodes (4): 3.1 Comparison table, 3.2 Why self-hosted Postgres on the VM is acceptable for preview (and not for production), 3.3 Why the baseline's "managed free fallback" does not work, 3. PostgreSQL (PostGIS mandatory)

### Community 197 - "9. Dev / preview / demo recommendation"
Cohesion: 0.50
Nodes (4): 9.1 Primary preview stack (₹0/month + domain), 9.2 Fallback preview options, 9.3 Re-verification cadence, 9. Dev / preview / demo recommendation

### Community 198 - "tsconfig.node.json"
Cohesion: 0.50
Nodes (3): @rovo/config/tsconfig/node.json, extends, include

### Community 199 - "backup.sh"
Cohesion: 0.83
Nodes (3): cleanup_snapshot(), backup.sh script, snap_query()

### Community 200 - "bootstrap.sh"
Cohesion: 0.83
Nodes (3): check_version(), bootstrap.sh script, ver()

### Community 202 - "ADR-P2-003: Production-mode Docker Compose is the deployment target for this phase"
Cohesion: 0.33
Nodes (5): ADR-P2-003: Production-mode Docker Compose is the deployment target for this phase, Consequences, Context, Decision, Revisit when

### Community 203 - "api-client/tsconfig.json"
Cohesion: 0.50
Nodes (3): extends, include, @rovo/config/tsconfig/react.json

### Community 204 - "devDependencies"
Cohesion: 0.22
Nodes (9): devDependencies, @types/node@catalog:, typescript@catalog:, @typescript/native@catalog:, vitest@catalog:, @types/node, typescript, @typescript/native (+1 more)

### Community 205 - "encoding/json.RawMessage"
Cohesion: 0.09
Nodes (18): ActionType, ActorType, Approval, ApprovalRequest, ApprovalStatus, AuditFilter, AuditPage, ConfigScope (+10 more)

### Community 206 - "i18n/tsconfig.json"
Cohesion: 0.50
Nodes (3): extends, include, @rovo/config/tsconfig/react.json

### Community 207 - "rateLimitSweepWorker"
Cohesion: 0.14
Nodes (8): RateLimitSweepArgs, rateLimitSweepWorker, AdminInactivityArgs, adminInactivityWorker, OTPBreakerArgs, otpBreakerWorker, QuoteSweepArgs, quoteSweepWorker

### Community 208 - ".presign"
Cohesion: 0.47
Nodes (8): checkfail(), checkpass(), env_default(), hdr(), req(), smoke.sh script, want_header(), want_status()

### Community 209 - "apptest.go"
Cohesion: 0.12
Nodes (13): hasTelugu(), TestDatasetShape(), TestValidateSlabs(), ValidateSlabs(), addon, addonGroup, category, coupon (+5 more)

### Community 210 - "00009_ratings_support_notifications.sql"
Cohesion: 0.14
Nodes (23): ix_notification_deliveries__notification, ix_notifications__inbox, ix_notifications__unread, ix_push_subscriptions__user, ix_ratings__restaurant, ix_ratings__rider, ix_reviews__restaurant_public, ix_support_tickets__order (+15 more)

### Community 211 - "00010_admin_platform.sql"
Cohesion: 0.13
Nodes (20): app_config, approval_requests, audit_logs, feature_flags, file_objects, idempotency_keys, ix_approval_requests__post_review, ix_approval_requests__queue (+12 more)

### Community 212 - "storage/main.tf"
Cohesion: 0.15
Nodes (22): aws_s3_bucket_lifecycle_configuration.kyc, aws_s3_bucket_lifecycle_configuration.logs, aws_s3_bucket_lifecycle_configuration.media, aws_s3_bucket_lifecycle_configuration.web, aws_s3_bucket_policy.this, aws_s3_bucket_public_access_block.this, aws_s3_bucket_server_side_encryption_configuration.this, aws_s3_bucket.this (+14 more)

### Community 213 - "x-app-env"
Cohesion: 0.06
Nodes (34): x-app-env, OTEL_EXPORTER_OTLP_ENDPOINT, ROVO_ADMIN_BOOTSTRAP_PASSWORD, ROVO_APP_HOSTS, ROVO_BOTCHALLENGE, ROVO_COOKIE_SECURE, ROVO_CUSTOMER_BASE_URL, ROVO_DATABASE_URL (+26 more)

### Community 216 - "scripts"
Cohesion: 0.67
Nodes (3): scripts, test, typecheck

### Community 217 - "Outbox"
Cohesion: 0.16
Nodes (8): FakePush, FakeSMS, PushPayload, PushSender, PushSubscription, service, Message, Outbox

### Community 218 - "Point"
Cohesion: 0.04
Nodes (66): nilIfEmpty(), scanAdmin(), hhmm(), isoWeekday(), openAt(), containsFold(), containsSubstr(), hoursView() (+58 more)

### Community 219 - "jobs"
Cohesion: 0.08
Nodes (30): if, needs, permissions, runs-on, jobs, e2e, lint-meta, openapi (+22 more)

### Community 220 - "admin_handlers.go"
Cohesion: 0.22
Nodes (8): 0. How to read this backlog, 1. Epic overview, 27 — Implementation Backlog (Phase 2), Appendix A — Requirement coverage map (P0 + committed P1), Appendix B — Effort roll-up (engineering stories only), Appendix C — Not in this backlog (by design), Appendix D — Stretch P1 handling, Appendix E — Lead's missing items (baseline §9, M1–M17) → stories

### Community 221 - "services"
Cohesion: 0.09
Nodes (21): internal, name, networks, data, edge, command, image, networks (+13 more)

### Community 222 - "react"
Cohesion: 0.29
Nodes (7): react@catalog:, react-dom@catalog:, react, react-dom, peerDependencies, react@^19.0.0, react-dom@^19.0.0

### Community 223 - "scripts"
Cohesion: 0.67
Nodes (3): scripts, test, typecheck

### Community 225 - "rovo"
Cohesion: 0.09
Nodes (20): Code of Conduct, Enforcement, Our pledge, Scope, Coding standards, Commits and pull requests, Contributing to rovo, Licensing & DCO (+12 more)

### Community 228 - "updates"
Cohesion: 0.09
Nodes (21): patterns, prefix, update-types, actions, go-minor, web-minor, day, interval (+13 more)

### Community 229 - "6. Go integration tests"
Cohesion: 0.22
Nodes (9): 6.1 Database provisioning and isolation, 6.2 sqlc queries and repositories, 6.3 Migrations, 6.4 PostGIS serviceability with Mahabubnagar fixtures, 6.5 River jobs and timers (fake clock), 6.6 Concurrency and race tests, 6.7 Per-subscriber jobs (River as outbox, R22/R42) and invariants, 6.8 SSE (+1 more)

### Community 232 - "00004_pricing_promotions.sql"
Cohesion: 0.23
Nodes (15): cities, coupon_redemptions, coupon_targets, coupons, fee_configs, ix_coupon_redemptions__user, ix_coupon_targets__target, ix_coupons__live (+7 more)

### Community 233 - "Sequence"
Cohesion: 0.17
Nodes (7): NewSequence(), RandomCrockford(), TestDefault(), TestSequenceDeterministic(), Default, Generator, Sequence

### Community 234 - "name"
Cohesion: 0.24
Nodes (18): steps, steps, steps, GITHUB_TOKEN, steps, steps, steps, steps (+10 more)

### Community 235 - "planning/README.md"
Cohesion: 0.50
Nodes (4): 19.1 Environments (baseline §4a), 19.2 Provider fakes (wire-level, shipped as small Go services in the repo), 19.3 Post-deploy smoke and synthetic checks, 19. Test environments and provider fakes

### Community 236 - "orders"
Cohesion: 0.23
Nodes (16): assert_order_bill_balanced(), ix_order_charges__order, ix_order_status_history__occurred, ix_orders__city_created, ix_orders__city_live, ix_orders__customer, ix_orders__restaurant, ix_orders__restaurant_live (+8 more)

### Community 237 - "database/main.tf"
Cohesion: 0.15
Nodes (24): aws_db_instance.this, aws_db_parameter_group.this, aws_db_subnet_group.this, aws_security_group.db, Terraform module: deploy/terraform/modules/database, output.db_name, output.endpoint, output.master_user_secret_arn (+16 more)

### Community 238 - ".CreateAddress"
Cohesion: 0.14
Nodes (8): lockMember(), makeDefault(), scanAddress(), trimmed(), AddressInput, AddressView, MePatch, Service

### Community 239 - "Provider"
Cohesion: 0.15
Nodes (9): NewFakePA(), ADR-012: Payment aggregator choice and abstraction, 0. Summary, 2. Naming conventions, CheckoutRequest, CheckoutResponse, FakePA, Provider (+1 more)

### Community 240 - "docker"
Cohesion: 0.33
Nodes (6): if, needs, permissions, runs-on, docker, packages

### Community 241 - "minio"
Cohesion: 0.09
Nodes (22): deploy, deploy, resources, MINIO_BROWSER, MINIO_REGION, MINIO_ROOT_PASSWORD, MINIO_ROOT_USER, cpus (+14 more)

### Community 242 - "api"
Cohesion: 0.12
Nodes (16): cap_drop, command, depends_on, expose, image, networks, ports, read_only (+8 more)

### Community 243 - "attributes"
Cohesion: 0.12
Nodes (15): description, label, options, placeholder, render, value, body, attributes (+7 more)

### Community 245 - "go"
Cohesion: 0.12
Nodes (16): POSTGRES_DB, POSTGRES_PASSWORD, POSTGRES_USER, ROVO_TEST_DATABASE_URL, env, if, needs, permissions (+8 more)

### Community 246 - "time.Time"
Cohesion: 0.05
Nodes (36): minuteOfDay(), adminTOTPAAD(), TestQuoteToken(), parseQuoteID(), quoteMAC(), signQuoteID(), verifyQuoteMAC(), ValidateTOTP() (+28 more)

### Community 247 - "worker"
Cohesion: 0.13
Nodes (15): migrate, condition, worker, cap_drop, command, depends_on, expose, image (+7 more)

### Community 256 - "migrate"
Cohesion: 0.13
Nodes (15): postgis, disable, cap_drop, command, depends_on, healthcheck, image, networks (+7 more)

### Community 257 - "time.Duration"
Cohesion: 0.07
Nodes (24): Store, ref(), statusErr(), Store, fieldErr(), ImagePurpose(), scanRow(), NewIdempotencyStore() (+16 more)

### Community 258 - "iam/main.tf"
Cohesion: 0.18
Nodes (23): aws_iam_openid_connect_provider.github, aws_iam_role.deploy, aws_iam_role.ecr_push, aws_iam_role_policy.deploy, aws_iam_role_policy.ecr_push, data.aws_caller_identity.current, data.aws_iam_policy_document.deploy, data.aws_iam_policy_document.deploy_trust (+15 more)

### Community 259 - "index.tsx"
Cohesion: 0.12
Nodes (11): absolute(), ApiClient, createApiClient(), axeViolations(), createTestProviders(), Providers(), createTestQueryClient(), DEFAULT_AXE (+3 more)

### Community 260 - "grafana"
Cohesion: 0.14
Nodes (14): GF_ANALYTICS_CHECK_FOR_UPDATES, GF_ANALYTICS_REPORTING_ENABLED, GF_AUTH_ANONYMOUS_ENABLED, GF_AUTH_ANONYMOUS_ORG_ROLE, GF_NEWS_NEWS_FEED_ENABLED, GF_SECURITY_ADMIN_PASSWORD, depends_on, environment (+6 more)

### Community 261 - "caddy"
Cohesion: 0.09
Nodes (23): condition, cap_add, cap_drop, depends_on, environment, image, networks, ports (+15 more)

### Community 262 - "postgis"
Cohesion: 0.14
Nodes (14): POSTGRES_DB, POSTGRES_INITDB_ARGS, POSTGRES_PASSWORD, POSTGRES_USER, TZ, command, environment, image (+6 more)

### Community 263 - "global"
Cohesion: 0.14
Nodes (13): env, global, evaluation_interval, external_labels, scrape_interval, service, rule_files, scrape_configs (+5 more)

### Community 264 - "rules"
Cohesion: 0.14
Nodes (13): description, runbook_url, summary, groups, name, rules, severity, team (+5 more)

### Community 265 - "args"
Cohesion: 0.26
Nodes (13): build, BUILD_TAGS, COMMIT, VERSION, args, context, dockerfile, build (+5 more)

### Community 266 - "options"
Cohesion: 0.19
Nodes (13): logging, driver, options, logging, max-file, max-size, logging, x-hardening (+5 more)

### Community 267 - "grafana"
Cohesion: 0.15
Nodes (13): GF_ANALYTICS_CHECK_FOR_UPDATES, GF_ANALYTICS_REPORTING_ENABLED, GF_NEWS_NEWS_FEED_ENABLED, GF_SECURITY_ADMIN_PASSWORD, depends_on, environment, image, networks (+5 more)

### Community 268 - "global"
Cohesion: 0.15
Nodes (12): env, global, evaluation_interval, external_labels, scrape_interval, service, rule_files, scrape_configs (+4 more)

### Community 269 - "body"
Cohesion: 0.15
Nodes (12): description, label, value, body, attributes, id, type, validations (+4 more)

### Community 270 - "smoke.sh"
Cohesion: 0.13
Nodes (16): concurrency, cancel-in-progress, group, env, GO_VERSION_FILE, POSTGIS_IMAGE, name, on (+8 more)

### Community 271 - "10. End-to-end tests"
Cohesion: 0.40
Nodes (5): 10.1 Stack and conventions, 10.2 Time control in E2E, 10.3 Golden flow (multi-actor, 4 browser contexts), 10.4 Failure scenarios, 10. End-to-end tests

### Community 272 - "log/slog.Logger"
Cohesion: 0.12
Nodes (11): AccessLog(), RequestContext(), routePattern(), New(), Up(), L(), statusClass(), WithRequestID() (+3 more)

### Community 273 - "postgis"
Cohesion: 0.17
Nodes (12): POSTGRES_DB, POSTGRES_INITDB_ARGS, POSTGRES_PASSWORD, POSTGRES_USER, TZ, command, environment, image (+4 more)

### Community 274 - "rules"
Cohesion: 0.17
Nodes (11): extends, rules, no-identical-paths, no-invalid-media-type-examples, no-unused-components, operation-4xx-response, operation-operationId, operation-operationId-unique (+3 more)

### Community 275 - "healthcheck"
Cohesion: 0.49
Nodes (11): healthcheck, healthcheck, interval, retries, start_period, test, timeout, healthcheck (+3 more)

### Community 276 - "services"
Cohesion: 0.20
Nodes (9): name, services, volumes, grafanadata, miniodata, pgdata, promdata, x-restart (+1 more)

### Community 277 - "mailpit"
Cohesion: 0.20
Nodes (10): MP_DISABLE_VERSION_CHECK, MP_SMTP_AUTH_ACCEPT_ANY, MP_SMTP_AUTH_ALLOW_INSECURE, environment, image, networks, ports, restart (+2 more)

### Community 278 - "providers"
Cohesion: 0.20
Nodes (9): apiVersion, path, providers, allowUiUpdates, disableDeletion, folder, name, options (+1 more)

### Community 279 - "datasources"
Cohesion: 0.20
Nodes (9): apiVersion, datasources, access, editable, isDefault, name, type, uid (+1 more)

### Community 281 - "outputs"
Cohesion: 0.18
Nodes (11): outputs, permissions, runs-on, steps, changes, backend, deploy, docker (+3 more)

### Community 282 - "healthcheck"
Cohesion: 0.47
Nodes (9): interval, retries, start_period, test, timeout, healthcheck, healthcheck, healthcheck (+1 more)

### Community 283 - "minio-init"
Cohesion: 0.25
Nodes (8): minio, condition, depends_on, entrypoint, image, restart, volumes, minio-init

### Community 284 - "mailpit"
Cohesion: 0.25
Nodes (8): MP_DISABLE_VERSION_CHECK, MP_SMTP_AUTH_ACCEPT_ANY, MP_SMTP_AUTH_ALLOW_INSECURE, environment, image, ports, restart, mailpit

### Community 285 - "prometheus"
Cohesion: 0.25
Nodes (8): command, extra_hosts, image, ports, profiles, restart, volumes, prometheus

### Community 286 - "minio"
Cohesion: 0.17
Nodes (13): MINIO_REGION, MINIO_ROOT_PASSWORD, MINIO_ROOT_USER, ROVO_S3_BUCKET_KYC, ROVO_S3_BUCKET_MEDIA, command, environment, image (+5 more)

### Community 287 - "groups"
Cohesion: 0.29
Nodes (6): groups, interval, name, rules, expr, record

### Community 288 - "6. Functional requirements — Restaurant partner (RES-*)"
Cohesion: 0.20
Nodes (10): 6.1 RES-ONB — Onboarding and approval, 6.2 RES-PROF — Profile, 6.3 RES-HOUR — Operating hours, holidays, temporary pause, 6.4 RES-MENU — Menu management, 6.5 RES-AVAIL — Item availability, 6.6 RES-ORD — Order management, 6.7 RES-PREP — Preparation status and prep time, 6.8 RES-ANLY — Basic analytics (+2 more)

### Community 289 - "00013_admin_auth.sql"
Cohesion: 0.67
Nodes (3): admin_login_throttle, admin_mfa_challenges, ix_admin_mfa_challenges__user

### Community 290 - "Competitor "paved path" review — Zomato, Swiggy, Toing"
Cohesion: 0.29
Nodes (6): Competitor "paved path" review — Zomato, Swiggy, Toing, Confirmed: our dispatch timing matches Swiggy's published model, Findings to act on, Sources (accessed 2026-11-12), Unverified / limits, Verdict

### Community 291 - "msw.ts"
Cohesion: 0.19
Nodes (14): renderAt(), server, createAppRouter(), renderAt(), server, API, at(), authHandlers() (+6 more)

### Community 292 - ".presign"
Cohesion: 0.33
Nodes (7): canonicalQuery(), canonicalRequest(), hmacSHA256(), signedHeaderNames(), stringToSign(), TestPresignMatchesAWSExample(), signer

### Community 293 - "onboarding.test.tsx"
Cohesion: 0.20
Nodes (12): allDocs(), complete(), Fake, partnerHandlers(), server, Fake, server, createAppRouter() (+4 more)

### Community 294 - "valkey"
Cohesion: 0.33
Nodes (6): valkey, command, image, ports, profiles, restart

### Community 295 - ".checkov.yaml"
Cohesion: 0.33
Nodes (5): compact, directory, framework, quiet, skip-check

### Community 296 - "rovo"
Cohesion: 0.18
Nodes (11): Contributing, Documentation, Highlights, License & trademark, Observability, Production-like stack, Quick start (local dev), Repository map (+3 more)

### Community 297 - "12. Taxes, invoices and compliance `[LEGAL]`"
Cohesion: 0.33
Nodes (6): 12.1 GST, 12.2 Income-tax TDS §194-O, 12.3 Data model for tax, 12.4 Rounding, 12.5 Invoices per order (customer), 12. Taxes, invoices and compliance `[LEGAL]`

### Community 298 - "contact_links"
Cohesion: 0.33
Nodes (5): blank_issues_enabled, contact_links, about, name, url

### Community 299 - "7. Consistency, idempotency and concurrency"
Cohesion: 0.40
Nodes (5): 7.1 Idempotency-Key on POST, 7.2 Concurrency control, 7.3 Transactional events (outbox) detail — amended 2026-10-04 per R22/R42, 7.4 Periodic jobs: catch-up semantics (M11), 7. Consistency, idempotency and concurrency

### Community 300 - "Env"
Cohesion: 0.20
Nodes (16): Env, adminClient(), ifMatch(), problemCode(), scalar(), square(), TestAdminCities(), TestAdminGeoAccess() (+8 more)

### Community 301 - "pull_request_template.md"
Cohesion: 0.40
Nodes (4): Checklist, Screenshots / recordings, Summary, Type

### Community 302 - ".Validate"
Cohesion: 0.32
Nodes (4): CouponContext, CouponResult, Service, service

### Community 303 - "scripts"
Cohesion: 0.67
Nodes (3): scripts, test, typecheck

### Community 304 - "openapi.yaml"
Cohesion: 0.40
Nodes (4): openapi.yaml, no-unused-components, operation-2xx-response, operation-4xx-response

### Community 306 - "observability/main.tf"
Cohesion: 0.23
Nodes (15): aws_cloudwatch_log_group.app, aws_cloudwatch_log_group.security, aws_cloudwatch_log_metric_filter.app_events, aws_cloudwatch_metric_alarm.cert_in_delivery, aws_sns_topic.alerts, aws_sns_topic_subscription.email, Terraform module: deploy/terraform/modules/observability, output.alerts_topic_arn (+7 more)

### Community 307 - "phone.ts"
Cohesion: 0.57
Nodes (6): E164, formatIndianMobile(), isValidIndianMobile(), maskIndianMobile(), normalizeIndianMobile(), toNationalMobile()

### Community 308 - "10. Ledger design (double-entry-lite)"
Cohesion: 0.40
Nodes (5): 10.1 Structure, 10.2 Chart of accounts (V1), 10.3 Worked example (prepaid order) — redone 2026-10-04 per R8 (RV-046), 10.4 Other events, 10. Ledger design (double-entry-lite)

### Community 313 - "ApiError"
Cohesion: 0.14
Nodes (11): ApiError, errorCode(), fallbackCode(), FieldError, isRecord(), ProblemDetails, STATUS_CODES, RFC-9457 (+3 more)

### Community 350 - "ci-ok"
Cohesion: 0.50
Nodes (4): if, needs, runs-on, ci-ok

### Community 353 - "4. Module boundary rules"
Cohesion: 0.50
Nodes (4): 4.1 The rules, 4.2 Compiler-enforced encapsulation (cheap and strong), 4.3 CI checks for what the compiler can't see, 4. Module boundary rules

### Community 356 - "Registry"
Cohesion: 0.22
Nodes (4): registerPlatformJobs(), AddWorker(), NewRegistry(), Registry

### Community 358 - "secrets/main.tf"
Cohesion: 0.27
Nodes (12): aws_kms_alias.this, aws_kms_key.this, aws_secretsmanager_secret.app, Terraform module: deploy/terraform/modules/secrets, local.kms_keys, output.app_secret_arns, output.kms_key_arns, output.kms_key_ids (+4 more)

### Community 359 - "customer/src/test/render.tsx"
Cohesion: 0.11
Nodes (32): server, pickedAddressStore, fillCart(), server, addToCart(), CART_TTL_MS, cartStore, lineKey() (+24 more)

### Community 361 - "18. Test data management"
Cohesion: 0.29
Nodes (7): 18.1 Principles, 18.2 Seed profiles, 18.3 Mahabubnagar `e2e` dataset (illustrative), 18.4 Factories / builders, 18.5 Production-derived data and anonymisation (DPDP), 18.6 Deterministic clocks and IDs, 18. Test data management

### Community 362 - "00014_otp_abuse.sql"
Cohesion: 0.40
Nodes (5): ix_otp_challenges__created, ix_otp_phone_locks__until, ix_sessions__device, otp_breaker_state, otp_phone_locks

### Community 363 - "5. Search (C-06)"
Cohesion: 0.67
Nodes (3): 5.1 Behaviour, 5.2 Telugu and transliteration, 5. Search (C-06)

### Community 364 - "geometry.ts"
Cohesion: 0.22
Nodes (11): geometryOf(), isPoint(), outlinePath(), parseOutline(), readPolygons(), Ring, rings(), square (+3 more)

### Community 365 - "20. Testability hooks required from backend and frontend"
Cohesion: 0.67
Nodes (3): 20.1 Backend, 20.2 Frontend, 20. Testability hooks required from backend and frontend

### Community 366 - "Client"
Cohesion: 0.09
Nodes (26): Client, Response, photo(), pngImage(), TestImageUploads(), TestKYCDocumentsReview(), testPicture(), menuItem() (+18 more)

### Community 367 - "2. Containers (C4 level 2)"
Cohesion: 0.50
Nodes (4): 2.1 Logical containers (same in every environment), 2.2 Production / staging shape (managed cloud, provider-neutral), 2.3 Local development shape (Docker Compose), 2. Containers (C4 level 2)

### Community 368 - "6. Real-time design"
Cohesion: 0.50
Nodes (4): 6.1 Channels and topics, 6.2 Delivery path: worker → API process, 6.3 Rider location ingestion, 6. Real-time design

### Community 369 - "money.ts"
Cohesion: 0.33
Nodes (13): addPaise(), assertPaise(), currencyFormatter(), formatMoney(), formatNumber(), formatterCache, money(), MoneyError (+5 more)

### Community 370 - "prod/outputs.tf"
Cohesion: 0.17
Nodes (9): Terraform module: deploy/terraform/envs/prod, output.alb_dns_name, output.cloudfront_domain, output.deploy_role_arn, output.ecr_push_role_arn, output.rds_endpoint, output.web_bucket, provider.aws (+1 more)

### Community 371 - "staging/outputs.tf"
Cohesion: 0.18
Nodes (9): Terraform module: deploy/terraform/envs/staging, module.iam, output.alb_dns_name, output.cloudfront_domain, output.deploy_role_arn, output.ecr_push_role_arn, output.rds_endpoint, output.web_bucket (+1 more)

### Community 372 - "22. Definition of Done, bug severity, triage SLAs, release gates"
Cohesion: 0.50
Nodes (4): 22.1 Definition of Done (story level), 22.2 Bug severity and triage SLAs, 22.3 Release quality gates (feeds doc 29 production readiness), 22. Definition of Done, bug severity, triage SLAs, release gates

### Community 373 - "misc.test.ts"
Cohesion: 0.27
Nodes (9): Countdown(), AddressLike, clean(), formatAddress(), formatDuration(), secondsUntil(), isTelanganaPinCode(), isValidPinCode() (+1 more)

### Community 374 - "3. DDL — geo, users, identity"
Cohesion: 0.21
Nodes (8): 3.1 geo, 3.2 users, 3.3 identity, 3. DDL — geo, users, identity, 8.1 Riders: cold profile + hot availability (split on purpose), 8.2 Deliveries and offers, 8.3 Safety and contact logs (M4), 8. DDL — dispatch (riders, deliveries)

### Community 375 - "3. Components: the Go modular monolith (C4 level 3)"
Cohesion: 0.67
Nodes (3): 3.1 Module map and dependency direction, 3.3 Event catalogue conventions, 3. Components: the Go modular monolith (C4 level 3)

### Community 376 - "1. Conventions"
Cohesion: 0.29
Nodes (7): 1.1 Naming, 1.2 Standard columns and triggers, 1.3 Database roles (managed-service friendly: no superuser required), 1.4 Soft delete vs. status policy, 1.5 Module ownership (08 §3), 1.6 Name reconciliation with sibling drafts, 1. Conventions

### Community 377 - "2. Entity-relationship diagrams (by module)"
Cohesion: 0.29
Nodes (7): 2.1 Geo, identity, users, 2.2 Catalog (restaurants and menus), 2.3 Quote, pricing, promotions, ordering, 2.4 Payments, dispatch, 2.5 Ledger, payouts, engagement, support, notifications, platform, 2.6 PA settlement & reconciliation, privacy and growth (added in v1.1), 2. Entity-relationship diagrams (by module)

### Community 378 - "2. Phone OTP authentication (members)"
Cohesion: 0.29
Nodes (7): 2.1 Flow, 2.2 Parameters (defaults, config per city in `auth_settings`), 2.3 Account creation, 2.4 Phone-number change, 2.5 SIM-swap and account takeover controls, 2.6 Provider fallback and alternative channels, 2. Phone OTP authentication (members)

### Community 379 - "ADR-P2-002: pgx with hand-written parameterised SQL instead of sqlc"
Cohesion: 0.33
Nodes (5): ADR-P2-002: pgx with hand-written parameterised SQL instead of sqlc, Consequences, Context, Decision, Revisit when

### Community 381 - "newOTPMetrics"
Cohesion: 0.50
Nodes (4): Options, newOTPMetrics(), register(), TestOTPMetricsShareARegistry()

### Community 382 - "5. DDL — quote & pricing, promotions"
Cohesion: 0.40
Nodes (5): 5.1 Cart decision: device cart + persisted quote (Lead ruling 12), 5.2 Fee configs (versioned per city / zone), 5.3 Tax rules [LEGAL], 5.4 Promotions, 5. DDL — quote & pricing, promotions

### Community 383 - "3. Routing maps"
Cohesion: 0.40
Nodes (5): 3.1 Customer (`apps/customer`, origin `app.<domain>`; apex redirects here [OPEN]), 3.2 Restaurant (`apps/restaurant`, origin `restaurant.<domain>`, UI name "rovo Partner"), 3.3 Rider (`apps/rider`, origin `rider.<domain>`, UI name "rovo Delivery Partner"), 3.4 Admin (`apps/admin`, origin `admin.<domain>`), 3. Routing maps

### Community 385 - "16. Localisation QA and accessibility audit"
Cohesion: 0.67
Nodes (3): 16.1 Telugu localisation QA, 16.2 Accessibility audit (manual, pre-release), 16. Localisation QA and accessibility audit

### Community 386 - "23. Traceability"
Cohesion: 0.67
Nodes (3): 23.1 Requirement ID prefixes → suites, 23.2 Tagging convention and report, 23. Traceability

### Community 387 - "2. Quality goals and risk-based prioritisation"
Cohesion: 0.67
Nodes (3): 2.1 Quality goals (what "good" means for V1), 2.2 Risk register driving test intensity, 2. Quality goals and risk-based prioritisation

## Knowledge Gaps
- **20 isolated node(s):** `RFC-9457`, `RFC-7946`, `RFC-9457`, `@rovo/config/tsconfig/react.json`, `@rovo/config/tsconfig/react.json` (+15 more)
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 2655 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **81 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `M1 — started (2026-11-16, branch `feat/m1-identity-geo-catalog`)` connect `rovo — Session Handoff` to `web_packages_i18n_src_index_usetranslation`, `Middleware`, `encoding/json.RawMessage`, `time.Time`?**
  _High betweenness centrality (0.135) - this node is a cross-community bridge._
- **What connects `RFC-9457`, `RFC-7946`, `RFC-9457` to the rest of the system?**
  _20 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `schema.d.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.01694915254237288 - nodes in this community are weakly interconnected._
- **Why does `isActive()` connect `web_packages_i18n_src_index_usetranslation` to `rovo — Session Handoff`?**
  _High betweenness centrality (0.131) - this node is a cross-community bridge._
- **Should `ui/src/index.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.03910840932117528 - nodes in this community are weakly interconnected._
- **Why does `rider` connect `rider` to `Phase 2 — Implementation Charter (binding for all implementation agents)`, `10 — Database Schema (logical + physical)`, `Middleware`, `12 — Authentication & Authorisation (Auth / RBAC)`, `10. End-to-end tests`, `06 — Delivery Partner (Rider) Workflow`, `07 — Admin Console Workflow`, `22 — Deployment Architecture`, `rovo`, `01 — Product Requirements Document (PRD)`, `8. Functional requirements — Admin (ADM-*)`, `apptest.go`, `4. Tokens, sessions, cookies, CSRF, CORS, SSE`, `00 — Planning Baseline (Lead Architect Brief)`, `rovo`, `1. Conventions`, `32 — Final Plan Summary (Phase 1 close-out)`, `08 — System Architecture`, `2. Phone OTP authentication (members)`?**
  _High betweenness centrality (0.086) - this node is a cross-community bridge._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.08130081300813008 - nodes in this community are weakly interconnected._