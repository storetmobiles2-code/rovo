# End-to-end tests

Playwright drives the four real web apps against the production-like Compose stack
(`deploy/compose/compose.prod.yaml`): Caddy, the built SPAs with their real CSP, the API, the
worker and PostgreSQL. Nothing is mocked in the browser except the public map-tile server, which is
blocked so the tests do not depend on it.

| File | What it proves |
|---|---|
| `tests/golden-flow.spec.ts` | A cash order from the cart to the daily cash report, through all four apps |
| `tests/order-endings.spec.ts` | The customer cancels in the free window; the restaurant rejects |
| `tests/auth-boundary.spec.ts` | A customer session is useless on admin and partner APIs |

## Run it

You need Docker, Node 22+ and pnpm, and a **fresh** stack: the first super admin can be
bootstrapped only once.

```sh
./scripts/dev-keys.sh .env
export ROVO_BUILD_TAGS=testhooks ROVO_PROD_TESTHOOKS_ADDR=:9191
docker compose -f deploy/compose/compose.prod.yaml --env-file .env up -d --build --wait

cd e2e
pnpm install --frozen-lockfile
pnpm exec playwright install chromium
pnpm test            # or: pnpm exec playwright test golden-flow --headed
pnpm report          # the HTML report; failures carry a trace, screenshot and page state
```

The suite can run again on the same stack. After `make prod-down DOWN_ARGS=-v`, also delete
`e2e/.state`.

In CI this is the `e2e` job. On failure it uploads the report and traces as `playwright-report`.

## How it works

- **Login codes** come from the test-hooks listener (`GET /_test/otp`), which exists only in images
  built with `-tags testhooks`, needs a secret, and is published on loopback only.
- **The admin** is created as in production: `rovo admin bootstrap` emails a setup link, read from
  Mailpit. The admin app has no `/setup` screen yet, so the setup itself is done through the API;
  signing in (password, then authenticator code) uses the real screen.
- **Demo data** comes from `rovo seed`.
- **Opening hours:** the owner sets the outlet to open round the clock on the Hours screen, so the
  result does not depend on the time of day.
- **No retries.** A test that passes only the second time is reported as a failure.
- The owner, rider and admin sign in once per run; each test gets a new customer. This keeps the
  suite inside the login rate limits.
