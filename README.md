# Mithril

Mithril connects Meta ad accounts and Square, retrieves paid Instant Form leads and ad spend, and computes saved lead-to-customer reports. The restored Overview remains a frontend preview; its dashboard and payment-review HTTP projections are not implemented. This repository contains one React/Vite frontend and one Go service that serves both the frontend and the JSON API.

## Local development

Requirements: Go 1.25.11+, Node.js 24+, npm, Docker, and sqlc 1.30.0.

1. Run `npm ci` and `npm ci --prefix web` to install the Railway IaC and frontend dependencies.
2. Copy `.env.example` to `.env.local`, add the Clerk development instance's publishable and secret keys, and replace the example credential-encryption key with a freshly generated 32-byte base64 value such as the output of `openssl rand -base64 32`.
3. Run `npm run build --prefix web` to create the initial frontend assets required by the Go server.
4. Run `make docker-up` to start PostgreSQL.
5. Run `make migrate` to create the database schema.
6. Run `make dev` to start the Go and Vite development servers together under a Worktrunk tether. You can alternatively run `make dev-api` and `make dev-web` in separate terminals without a tether.

The Vite server runs at `http://localhost:5173` and proxies `/api` and `/health` to Go on port 8080.
The Go executables and Vite load `.env.local` directly for local development. Existing process environment variables take precedence over values in that file. Docker Compose receives the same file explicitly through its Make targets.

## Public homepage

The public `/` route shows the static Flywheel landing page without loading Clerk or requesting protected data. The existing Overview is at `/app`; Connections and payment review retain their existing routes. The signup form posts to the public `POST /api/v1/waitlist` endpoint. Valid emails are trimmed, lowercased, and saved once in `waitlist_signups`, with the original signup timestamp preserved for duplicates. Apply migration `000009_waitlist` before deploying this version.

View signups directly in PostgreSQL:

```sql
SELECT email, created_at FROM waitlist_signups ORDER BY created_at DESC;
```

The landing palette uses the `landing-*` Tailwind theme tokens in `web/src/styles.css`, independently of the app's dark theme.

## Frontend styling

The frontend uses Tailwind CSS through the Vite plugin. Component layouts and states use utility classes in JSX; `web/src/styles.css` contains the shared `@theme` palette, base element defaults, and responsive variants. Use named color utilities such as `bg-canvas`, `text-accent`, and `border-line` instead of adding hex values to components.

The dark palette includes cyan `accent` (`#4dc1cf`), pale green `positive` (`#dff2c8`) for status highlights and focus outlines, and coral `coverage-missing` (`#ff675b`) with `coverage-missing-text` (`#ff857b`) for unsent payment coverage. Error, warning, and information notices each have separate surface and border tokens. All colors, including hover states and the plum-tinted surfaces, are defined in the theme block.

The `mobile` and `tablet` variants preserve the existing 640px and 1100px boundaries. The `dashboard`, `dashboard-compact`, and `dashboard-short` variants apply within `data-dashboard` at widths of at least 1000px, with the latter two adjusting layouts at heights of at most 960px and 800px. The date control uses `data-date-control` to share the heading row while other dashboard content spans both columns.

## Frontend development with HTTP mocks

Run `npm run dev:mock --prefix web` to preview provider connections, Overview, and payment review without running Go or PostgreSQL. Open the local URL printed by Vite and sign in through the real Clerk development instance. The existing Clerk publishable key in the root `.env.local` and a user with exactly one Organization membership are still required. This mode does not provide a fake login or bypass the organization gate.

The Vite development server responds to application HTTP requests with synthetic Pineapple Carpet Cleaning data, including `/api/v1/me`. Provider authorization navigates back to the local Connections page using a simulated success URL; no Square or Meta credentials are requested. Selecting an ad account updates the synthetic connection for that server session. The UI and Effect clients use the same requests and runtime decoding as the real backend.

The merged backend implements `/me` and all connection endpoints. Dashboard and payment-issue projections are still pending. To develop against **live connections with synthetic reporting**, start the Go backend and run `npm run dev:reporting-mock --prefix web`. This explicit mode intercepts only `/api/v1/dashboard` and `/api/v1/payment-issues`; `/me`, connection reads, authorization, assets, and selection go to `VITE_API_ORIGIN`, including real errors. Reporting fixtures are independent of live connection state and must not be treated as actual business results. Ordinary `npm run dev --prefix web` uses the real backend for every request.

Meta setup follows the current contract: choose an ad account only when several are available, automatically submit the only account, and display the backend-created Flywheel Purchases dataset. Incomplete delivery authorization retries the saved account without another login; inaccessible accounts offer reconnection.

Select a scenario before starting either mock server, for example:

```sh
MITHRIL_MOCK_SCENARIO=setup npm run dev:mock --prefix web
```

| Scenario | Behavior |
| --- | --- |
| `current` (default) | Both providers connected, with deterministic freshness and active tracking. |
| `setup` | Disconnected providers; exercise both authorization returns and Meta selection. |
| `reauthorization` | Both providers need reconnection. |
| `empty-assets` | Meta is authorized but has no selectable ad accounts. |
| `single-account` | Automatically completes setup for the only available ad account. |
| `delivery-authorization` | Saved dataset setup fails provisioning once; Retry setup succeeds without login. |
| `provider-unavailable` | The first authorization request fails temporarily; retry succeeds. |
| `malformed-response` | Connection, dashboard, and payment response decoding fail safely. |
| `stale` / `square-stale` | One source is stale while the other remains current. |
| `partial-unavailable` / `square-unavailable` | One source is unavailable while the other remains usable. |
| `unavailable` | Both reporting sources are unavailable. |
| `zero-spend` | No ad spend with nonzero attributed revenue; no numeric ROAS. |
| `empty` | Zero totals and no payment issues. |
| `delivery-attention` | Three delivery issues, included in completed but not sent value. |
| `page-error` | The first later payment page fails; retry recovers without losing rows. |

Restart the server to reset synthetic changes or select a different scenario. This is local, synthetic data shared by browser tabs using that mock server; it is not a tenant authorization service. The server binds to loopback. Real Clerk requests are never mocked.

Overview defaults to the last 30 completed calendar days in the selected Meta account timezone, or the browser timezone when unavailable. Applied dates stay in the URL. Custom dates affect reporting only after Apply. Payment review uses the same dates and the reporting timezone; direct entry loads that context, with explicitly labeled UTC on failure. Money is formatted using each currency's minor-unit precision. Meta attribution and Square coverage are independent measurements.

Reporting fixtures scale money deterministically to the inclusive date range and place payment completion timestamps within it. The 30-day `current` fixture matches the contract's sample totals. Mock pagination returns up to five rows per page (within the requested limit), so ten unmatched payments exercise Load more. Restarting resets the one-time `page-error` failure. These behaviors remain entirely at the development HTTP boundary.

Use `npm run dev --prefix web` to return to the real API proxy. Mock behavior exists only in the explicitly selected Vite development mode; production has no fallback to fixtures. Builds using `--mode mock` or `--mode reporting-mock` are rejected. Run `npm run verify:mock-boundary --prefix web` to verify production artifact exclusion, mock-build rejection, explicit full/reporting-only mock responses, live connection passthrough, and propagation of an ordinary backend failure without fixtures. The check creates temporary output and loopback servers and cleans them up afterward.

## Worktrunk

The tracked Worktrunk configuration copies ignored local dependencies and environment files into each new worktree, assigns deterministic per-branch ports to Go, Vite, and PostgreSQL, starts PostgreSQL, and applies migrations. Removing a worktree stops its PostgreSQL container and deletes its worktree-specific database volume.

Run `wt switch --create <branch>` to create and initialize a worktree. Check the generated `.env.local` in that worktree for its server URLs and ports.

`make dev` runs both development servers under Worktrunk's tether. Worktrunk terminates their complete process trees automatically when the worktree is removed, even when removal does not run the repository's cleanup hook.

## Verification

Run `make verify` for formatting checks, static analysis, tests, production builds, and the Docker build.

Run `make generate` after changing SQL queries or migrations. `make generate-check` verifies that the checked-in `sqlc` output is current without relying on the worktree being clean.

## Clerk

Before deploying, configure the Clerk instance as an invitation-only, organization-based application:

1. On the Clerk **Access mode** page, select **Invite-only**.
2. Enable Organizations with **Membership optional**.
3. Disable user-created Organizations in Organization settings.
4. Create the **Pineapple Carpet Cleaning** Organization in the Clerk Dashboard.
5. Invite each authorized user and add them to that Organization. Do not expose public sign-up or organization-creation UI in Mithril.

Mithril automatically activates a signed-in user's sole Organization. Accounts with no Organization membership are denied access, and accounts with multiple memberships are not supported yet.

Set `CLERK_SECRET_KEY` only as a runtime variable. `VITE_CLERK_PUBLISHABLE_KEY` is browser-safe and must be available to the Vite build. For the Docker image, pass it as `--build-arg VITE_CLERK_PUBLISHABLE_KEY=...`; configure the corresponding build variable in Railway.

## Provider credential encryption

`CREDENTIAL_ENCRYPTION_KEYS` is a JSON object whose keys are version IDs and whose values are base64-encoded 32-byte AES keys. `CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID` selects the key used for new writes. Both are server-only runtime variables; never expose either through a `VITE_` variable or commit production values.

Key rotation is additive:

1. Add the new key to `CREDENTIAL_ENCRYPTION_KEYS` while retaining every key still referenced by `provider_connections.encryption_key_version`.
2. Deploy with the new version selected by `CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID`. New credential writes now use it, while old credentials remain readable.
3. Use a future administrative re-encryption operation to read and re-save every credential that still references the old version. Project 1 deliberately does not automate this operation.
4. Verify no `provider_connections` row references the old version.
5. Only then remove the old key and deploy again. Removing a key that is still referenced makes those credentials unreadable and requires reconnection or restoration of the key.

## Railway

Railway infrastructure is declared in `.railway/railway.ts`. It creates the Mithril service and PostgreSQL database, connects the database's private `DATABASE_URL`, deploys `main` only after its GitHub checks pass, and configures the Docker build, migration pre-deploy command, start command, restart policy, and `/health` readiness check.

The TypeScript IaC requires Node.js 22 or newer, the repository's root npm dependencies, and Railway CLI 5.42.1 or newer. To create or update the infrastructure:

1. Run `npm ci`.
2. Log in with `railway login`, then create or link the target Railway project.
3. Run `railway config plan` and review the proposed changes.
4. Run `railway config apply`.
5. In the new Mithril service, set `CLERK_SECRET_KEY`, `VITE_CLERK_PUBLISHABLE_KEY`, and `CREDENTIAL_ENCRYPTION_KEYS`. Their `preserve()` declarations keep Railway's current values out of source control and prevent later IaC applies from deleting them. The checked-in `CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID` must name the production key in that JSON object.
6. Generate a public domain for the Mithril service and redeploy after setting the variables.

Use a production credential-encryption key generated from cryptographically secure random bytes. `CLERK_SECRET_KEY` and both credential-encryption settings are server-only; `VITE_CLERK_PUBLISHABLE_KEY` is browser-safe and is also available to the Docker build. Keep `STATIC_DIR=/app/web/dist` and `MIGRATIONS_DIR=/app/db/migrations` from the image unless the image layout changes.

The dedicated `./migrate` binary runs in Railway's pre-deploy phase. The serving process runs only `./mithril`; ordinary restarts do not execute migrations.

### Square backend integration

Set all four backend variables to enable Square:

- `SQUARE_APPLICATION_ID` and `SQUARE_APPLICATION_SECRET`: the Square application credentials.
- `SQUARE_ENVIRONMENT`: `sandbox` or `production`.
- `SQUARE_REDIRECT_URI`: the registered absolute `/oauth/square/callback` URL. Use HTTPS; HTTP is accepted only for localhost Sandbox development (`APP_ENV=development`).

Leaving all four unset preserves foundation-only startup. A partial configuration fails startup. These values never belong in frontend build arguments. Apply migration `000002_square` with the existing migration command before running the backend. A database that already ran Meta migrations `000003` or later before this branch was merged will skip `000002`; its upgrade needs a separate plan to apply the missing Square schema without losing existing data. Fresh databases and databases still at the foundation migration apply the full sequence normally.

The application requests `MERCHANT_PROFILE_READ`, `PAYMENTS_READ`, and `CUSTOMERS_READ`. The authenticated `POST /api/v1/connections/square/authorize` response gives the browser its authorization URL and sets an HttpOnly state cookie. Initiation and callback must use the same hostname. The callback validates that cookie and consumes its database attempt once. It returns the fixed redirect from `docs/api.md`; `GET /api/v1/connections` exposes safe local status. Reconnecting a different merchant is rejected and preserves the original connection and payments.

Square uses different Sandbox authorization and API hosts (`squareupsandbox.com` and `connect.squareupsandbox.com`). The backend selects these from the environment and pins Square API version `2026-09-16`. Confidential OAuth credentials remain in the foundation's encrypted credential service and refresh after six days. A revoked grant requires reconnection; temporary provider failures retain existing credentials.

The supervised poller runs at startup and hourly, discovers every location (including inactive locations), and follows every Payments cursor using one fixed update window. Ordinary runs overlap the successful shared checkpoint by five minutes. Failed runs retain that checkpoint. New-location catch-up and recovery after failure replay from the initial connection baseline across all retained locations. The failure bit remains visible until successful completion; a newly discovered location can briefly show `failed` while catch-up is underway. Inaccessible retained locations, the five-minute run budget, and the 1,000-page limit fail visibly instead of silently truncating work.

Payment completion is immutable: use Square's card capture timestamp when available; otherwise freeze `updated_at` from the first observed `COMPLETED` response as the approved estimate. That estimate can be later than actual completion and affect tracking inclusion, reporting dates, and the seven-day customer deadline. Amounts use `amount_money` integer minor units and currency; tips/total fields and refunds do not change that convention.

Only minimal payment facts and eligibility are durable. The backend retrieves the current Payment and Customer for pending/waiting checks and delivery preparation; email, phone, hashes, customer IDs, and full provider objects are never persisted. Proven missing contacts wait for seven days, then become unmatched. Lookup failures remain pending, including after the deadline. A later canonical Payment update can reconsider unmatched records; Customer-only changes after the deadline are not independently polled.

The server-only `SquareService` exposes `ListPayments`, `GetPayment`, and `PreparePayment` for later consumers. `PreparePayment` returns transient contacts only after checking current eligibility. Connecting Square leaves tracking inactive. A future operational pilot caller can use `PrepareTestPayment` for one controlled payment while inactive, then `ActivateTracking` to set the prospective start once. This project adds neither an activation CLI/browser endpoint nor Meta delivery, reporting, or aggregation. Automated tests use disposable PostgreSQL and a simulated Square network; real seller authorization remains a separate configured Sandbox acceptance check.

## Meta connection setup

The preserved connection backend uses a user-token Facebook Login for Business configuration and
Meta's Business On Behalf Of API. Set `META_APP_ID`, `META_APP_SECRET`,
`META_LOGIN_CONFIG_ID`, `META_PARTNER_BUSINESS_ID` (the portfolio that owns the
app), `META_PARTNER_SYSTEM_USER_TOKEN` (an admin system-user token from that
portfolio), and `META_REDIRECT_URI` together. Store the token in a secret manager
or the ignored `.env.local` for development; never commit it. Leaving all values
empty disables live Meta operations with a safe 503 response; stored state remains
readable. Partial or invalid configuration prevents startup.

The customer grants a user token once. Flywheel uses it to find or create the
"Flywheel Purchases" dataset, associate it with the selected ad account, establish
the On Behalf Of relationship, and assign that ad account to the customer system user.
Flywheel verifies that the customer system user can read the dataset.
Flywheel stores the customer system-user token in the encrypted credential service
for delivery and reporting. If provisioning fails, the saved dataset is retained
and selection can be retried without another customer login. The user-token
configuration needs `business_management` and `ads_management`; the partner admin
token needs `business_management`, `ads_management`, and `ads_read`. Confirm app
access tiers and review requirements in the Meta dashboard. See
[Meta's Business On Behalf Of guide](https://developers.facebook.com/docs/marketing-api/business-manager/guides/on-behalf-of/).
The backend pins Graph API and the login dialog to `v25.0`.

The callback must be exactly `/oauth/meta/callback` on the configured HTTPS origin,
with no query string or fragment. Development also accepts HTTP on loopback
addresses, for example `http://localhost:8080/oauth/meta/callback`. Use the Go
backend port for local OAuth: the Vite proxy does not forward this callback.
Initiation and callback must share the browser's cookie host. The final redirect
is the fixed `/connections` route on that backend origin.

Run migrations before starting the backend. Migration `000003` adds OAuth
attempts and selection metadata; `000005` retains the old setup column while a
previous release may still be serving; `000006` records the OAuth purpose and
token type. Tokens use the foundation's encrypted credential service. Setup
requests for the same Meta business are serialized. Retries reuse the saved
dataset or recover one by name. Reconnection clears the selected account so access can be chosen again; setup reuses the Flywheel dataset.

Connection reads report locally known expiry and the last observed authorization
state. Asset operations inspect the token, detect revocation or missing grants,
and mark the connection as needing reauthorization. There is no refresh-token
grant or background renewal process. System-user tokens can have no scheduled expiry but
are still revocable. The client business can remove authorization in Meta Business
Settings under Connected apps; reconnect through the website to restore access.

Automated tests use disposable PostgreSQL and a local Meta HTTP server. Before
production acceptance, use the actual approved app and client portfolio to verify
OAuth, owned/shared paginated assets, selection, restart persistence, Connected apps
revocation, and reconnection. Synthetic tests cannot certify Meta app approval.
Conversions API delivery, Insights, dashboard aggregation, and Square integration
are outside this feature; do not send Purchase events during this connection test.

## Restored Meta reporting workflow

The application restores the Meta connection screen at `/connections` and the
automatic reporting workers from `0cf9153`, with the homepage branch’s existing
Tailwind styling and `/app` routing. The homepage, waitlist and privacy policy
remain available. Existing upload tables and migrations are retained; no schema
downgrade or data deletion is needed. The CSV upload screens and upload workers
are not part of the restored application flow.

With Meta and Square configured, normal reporting runs at startup and checks
hourly for due refreshes. `REPORTING_TEST_MODE=true` instead runs the existing
development-only test-lead/Square sandbox loop; results are aggregate API log
records, not dashboard results. See [provider validation](docs/validation.md).

The historical Overview and payment-review frontend require the explicit mock
modes described above. `/api/v1/dashboard` and `/api/v1/payment-issues` are not
registered by the restored server; connecting an account does not make those
screens display real reports. `LeadReportService.Get` remains the backend read
interface for saved automatic reports.

## Example data and private configuration

The checked-in report CSVs contain synthetic contacts, identifiers, and spend.
Their formats and limits are documented in
[the fixture provenance](internal/integration/testdata/report_uploads/README.md).
Dashboard mock data is synthetic and does not represent customer results.

Use your own Clerk, Meta, and Square development credentials in `.env.local`.
The encryption key in `.env.example` is deliberately public example data; replace
it with a newly generated key before storing any provider credentials. Never
commit local environment overrides, exported customer data, or development logs.
