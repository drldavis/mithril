# Application foundation implementation plan

## Goal and scope

Build Project 1 of `docs/projects.md`: a deployable React/Vite/Effect website and Go API that Kevin can access through Clerk, with tenant-scoped PostgreSQL identity, secure provider-credential storage, Railway deployment controls, and lifecycle support for later in-process synchronization loops.

The repository currently contains product documentation only. This plan creates the application from scratch while following the Reclaim backend shape: Echo routing, handler → service → store boundaries, `pgx`, `sqlc`, versioned migrations, structured `slog`, and graceful shutdown.

Project 1 does not implement Square or Meta OAuth, Square polling, Meta delivery/reporting, the attribution dashboard, self-service tenant administration, a generic scheduler, or a separate worker.

## End-to-end implementation overview

```text
Browser
└── React AuthenticationGate
    ├── signed out → Clerk sign-in
    └── signed in → Effect MeApi.get(Clerk bearer token)
        └── GET /api/v1/me
            └── Echo authentication middleware
                ├── ClerkVerifier verifies JWT
                └── IdentityService resolves/provisions Tenant + User
                    └── IdentityStore transaction → PostgreSQL

Railway deployment
├── build multi-stage Docker image
├── pre-deploy: migrate → PostgreSQL
├── start: mithril
└── /health gates traffic on PostgreSQL readiness

Future provider service
└── CredentialVault seals credential JSON with active AES-256-GCM key
    └── ProviderConnectionStore persists ciphertext scoped by Tenant
```

Production uses one Railway web service and one Railway PostgreSQL service. Railway GitHub autodeploy must have **Wait for CI** enabled. CI verifies migrations against disposable PostgreSQL but never receives production database credentials. Railway runs the dedicated `migrate` binary as its pre-deploy command; migration failure blocks the new release.

## Architecture constraints

- Go module: `github.com/drldavis/mithril`; frontend package manager: npm.
- The final container contains one Go binary plus compiled frontend files. Go serves the API, `/health`, and SPA assets.
- Vite proxies `/api` and `/health` to Go during local development.
- React owns rendering and Clerk components. Effect owns API execution, runtime schema decoding, typed failures, and client-service wiring.
- Protected backend requests derive internal Tenant and User context only from a verified Clerk token.
- `sqlc` output is confined to the store layer. Handlers and middleware do not import generated query types.
- PostgreSQL is the only durable store. Provider credentials reach PostgreSQL only after authenticated encryption.
- Tests exercise HTTP, rendered UI, service APIs, or process lifecycle. Test doubles appear only at Clerk, network, clock, filesystem, signal, or other external boundaries.
- Keep the initial shell intentionally plain with local CSS; do not introduce a component framework.

## Commit boundaries

This plan uses three commits. The second is a complete authentication vertical slice that can be reviewed and rolled back separately from platform scaffolding. The third isolates credential cryptography and persistence for focused security review. Every commit builds and passes its own tests.

## Step 1 — Establish the deployable application platform

### Outcome

The repository contains a locally runnable and production-buildable Go/React application, versioned foundation schema, public database-backed health check, SPA delivery, graceful process lifecycle, CI, and Railway deployment configuration. No protected business endpoint exists yet.

### Depends on

None.

### Files

Create or modify:

- `.gitignore`
- `.dockerignore`
- `.env.example`
- `.config/wt.toml`
- `.worktreeinclude`
- `README.md`
- `Makefile`
- `docker-compose.yml`
- `Dockerfile`
- `.railway/railway.ts`
- `.railway/tsconfig.json`
- `package.json`
- `package-lock.json`
- `.github/workflows/ci.yml`
- `go.mod`
- `go.sum`
- `cmd/mithril/main.go`
- `cmd/migrate/main.go`
- `internal/app/app.go`
- `internal/app/app_test.go`
- `internal/background/supervisor.go`
- `internal/background/supervisor_test.go`
- `internal/config/config.go`
- `internal/config/config_test.go`
- `internal/database/database.go`
- `internal/handler/health.go`
- `internal/httpapi/errors.go`
- `internal/httpapi/router.go`
- `internal/httpapi/router_test.go`
- `internal/logging/logging.go`
- `internal/migrations/migrations.go`
- `db/migrations/000001_foundation.up.sql`
- `db/migrations/000001_foundation.down.sql`
- `web/package.json`
- `web/package-lock.json`
- `web/tsconfig.json`
- `web/tsconfig.app.json`
- `web/tsconfig.node.json`
- `web/vite.config.ts`
- `web/eslint.config.js`
- `web/index.html`
- `web/src/main.tsx`
- `web/src/App.tsx`
- `web/src/App.test.tsx`
- `web/src/styles.css`
- `web/src/test/setup.ts`

### Changes

1. Initialize the Go module and install Echo v4, `pgx` v5, `golang-migrate`, structured local-log formatting, and test dependencies. Build separate `mithril` server and `migrate` entry points so each process has one responsibility and returns a nonzero exit status on failure.
2. Add configuration loading with explicit development defaults only where safe. Both Go entry points load an optional root `.env.local` for local development without overriding existing process variables; Vite reads the same file through its native env loader. The server requires `DATABASE_URL`, validates `PORT`, accepts `STATIC_DIR`, and never logs environment values. Both binaries reject unexpected arguments, and invalid configuration fails before opening a listener or applying migrations.
3. Add the dedicated `migrate` binary, backed by the versioned migrations directory. It applies all pending migrations and treats “no change” as success.
4. Create the approved `tenants`, `users`, and `provider_connections` tables, constraints, foreign keys, indexes, and timestamps exactly as defined in `data-models.md`. Enable `pgcrypto` for `gen_random_uuid()` if the selected PostgreSQL version requires it. The down migration removes only objects created by this migration in dependency-safe order.
5. Add the `pgxpool` connection boundary and a health handler. `GET /health` performs a bounded database ping and returns only `200 {"status":"ok"}` or `503 {"status":"unavailable"}`.
6. Add a centralized JSON error renderer and request-ID middleware. Unknown `/api` and `/api/...` paths return the approved `404 not_found` envelope; they must never fall through to the SPA.
7. Add filesystem-based production asset serving with `index.html` fallback for frontend routes, immutable caching for fingerprinted assets, and no caching for `index.html`. Missing production assets fail startup instead of serving a broken shell.
8. Implement a background supervisor that starts registered `Run(context.Context) error` loops under the application context, assigns a run correlation ID, reports failures through `slog`, cancels on shutdown, and exposes bounded `Wait`. Register no production loop in Project 1.
9. Implement graceful handling of `SIGINT` and `SIGTERM`: cancel the shared context, stop accepting HTTP requests, wait for HTTP and loop completion under one timeout, log timeout without secrets, and exit.
10. Scaffold Vite, React, Effect, TypeScript, ESLint, Vitest, and Testing Library. Render a minimal application title in Step 1; Step 2 replaces it with the authentication gate. Configure relative same-origin API paths and the development proxy.
11. Build a multi-stage Docker image: npm install/test-independent production build, Go build, and a minimal non-root runtime containing the binary, migrations, CA certificates/timezone data needed by integrations, and `web/dist`.
12. Configure Railway's project-level TypeScript infrastructure as code to create the application and PostgreSQL services, reference the database's private URL, deploy `main` only after its GitHub checks pass, use the Dockerfile, run `./migrate` as the pre-deploy command, start `./mithril`, check `/health`, and apply a bounded health-check/restart policy. Preserve externally supplied Clerk and encryption secrets without committing their values.
13. Add local PostgreSQL through Docker Compose plus Make targets for dependency startup, migration, frontend/backend development, formatting, linting, tests, builds, and Docker build. Document local environment setup without including real secrets.
14. Add GitHub CI on pushes to `main` and pull requests. Use a PostgreSQL service and run migration verification, Go formatting/vetting/tests/build, frontend formatting/lint/typecheck/tests/build, and Docker build. Do not add a CI production-deploy secret or production migration step.
15. Add the repository Worktrunk setup used by Reclaim, adapted for this web application. New worktrees copy ignored local environment/dependency files, assign deterministic per-branch Go/Vite/PostgreSQL ports and a collision-resistant Compose project name before fallible setup, install Go and npm dependencies, build initial frontend assets, start their own PostgreSQL instance, and apply migrations. The normal combined development target runs under a tether that owns both the Go and Vite process trees so they stop whenever the worktree disappears. Startup and removal derive the Compose identity directly from the branch so cleanup remains isolated even after partial initialization.

### Invariants and failure behavior

- `serve` never runs production migrations.
- Railway does not start the new release when `migrate` exits nonzero.
- Health does not call Clerk or disclose which dependency failed.
- The old Railway release may remain active during migration, so migrations must be backward-compatible.
- API routes always produce JSON; frontend fallback handles only non-API `GET`/`HEAD` routes.
- Shutdown must not wait indefinitely for a background loop.

### Tests

- Apply all migrations to fresh PostgreSQL, re-run with no changes, and verify the schema constraints through externally visible insert outcomes.
- Observe `/health` returning 200 with available PostgreSQL and 503 after its database boundary is unavailable.
- Observe an unknown API route returning the standard JSON 404 and a frontend route returning the SPA document.
- Start a controllable loop through the supervisor, cancel it, and observe bounded completion; observe timeout behavior for a deliberately non-cooperative boundary double.
- Verify missing/invalid configuration prevents startup and does not print configuration values.
- Render the Step 1 React application and verify its visible shell; run a production frontend build.
- Build the final Docker image.
- Dry-run the Worktrunk lifecycle hooks and verify their rendered ordering and distinct per-branch ports. Verify the generated environment configures Compose, Go, and Vite consistently.

### Verification

```text
make format-check
make lint
make test
make build
make docker-build
```

### Commit message

`Establish deployable application foundation`

## Step 2 — Add the Clerk-protected tenant application shell

### Outcome

An invited Clerk user with exactly one Organization membership can open the website without an organization chooser, be atomically mapped to internal Tenant and User records, see the Tenant name, and sign out. Invalid, unavailable, organization-less, multiple-organization, and cross-tenant sessions produce the approved behavior without leaking token or external identity details.

### Depends on

Step 1.

### Files

Create or modify:

- `.env.example`
- `README.md`
- `Dockerfile`
- `go.mod`
- `go.sum`
- `sqlc.yaml`
- `db/queries/identities.sql`
- `internal/store/` generated `sqlc` files
- `internal/store/identity.go`
- `internal/auth/clerk_verifier.go`
- `internal/auth/clerk_verifier_test.go`
- `internal/auth/clerk_directory.go`
- `internal/middleware/authentication.go`
- `internal/service/errors.go`
- `internal/service/identity.go`
- `internal/handler/me.go`
- `internal/httpapi/errors.go`
- `internal/httpapi/router.go`
- `internal/integration/authentication_test.go`
- `internal/integration/tenant_isolation_test.go`
- `web/package.json`
- `web/package-lock.json`
- `web/src/main.tsx`
- `web/src/App.tsx`
- `web/src/auth/AuthenticationGate.tsx`
- `web/src/auth/ClerkApplication.test.tsx`
- `web/src/auth/ClerkSession.ts`
- `web/src/api/ApiError.ts`
- `web/src/api/MeApi.ts`
- `web/src/api/schemas.ts`
- `web/src/components/ProtectedShell.tsx`
- `web/src/App.test.tsx`
- `web/src/styles.css`

### Changes

1. Configure `sqlc` for PostgreSQL/`pgx` and add identity queries. Keep generated code in `internal/store`; wrap the generated queries with an identity store that owns transaction boundaries.
2. Add narrow Clerk boundaries: a token verifier that returns verified Clerk user and active-organization claims, and a directory client that confirms the user has exactly one Organization membership matching the active organization before returning the organization display name during first provisioning. Use Clerk's Go SDK in production.
3. Cache Clerk signing keys by key ID for a bounded lifetime. A new key ID causes a fresh fetch. Distinguish caller authentication failures from Clerk/JWKS availability failures without logging the bearer token.
4. Implement `IdentityService.Resolve`: reject a missing active organization; verify through Clerk that the user has exactly one Organization membership matching that active organization; use a read-only database path for an existing matching User/Tenant; resolve an existing Tenant by Clerk organization ID when only the User is missing; fetch the organization name only when the Tenant itself must be provisioned; and call one transactional store operation to insert/select Tenant and User under unique constraints.
5. In the provisioning transaction, never update an existing User to a different Tenant. Roll back and return `forbidden` on mismatch. Concurrent first requests must converge on the same records.
6. Add protected-route middleware that parses the exact `Bearer <token>` form, invokes the verifier and identity service, and attaches one immutable `RequestIdentity` containing internal UUIDs and the Tenant name. The middleware depends on service interfaces, not generated queries.
7. Implement `GET /api/v1/me` as a mapping from `RequestIdentity` to the approved response. It performs no additional Clerk or database work after middleware resolution.
8. Extend the error renderer with the approved stable codes and safe messages. Include the request ID in every API error and response headers. Map invalid tokens to 401, missing organization or identity mismatch to 403, transient Clerk/PostgreSQL failures to 503, and unexpected failures to 500.
9. Install and configure Clerk React. The browser receives only the publishable key; the Docker build accepts it as a non-secret build argument. `CLERK_SECRET_KEY` remains runtime-only in Railway.
10. Configure Clerk Organization membership as optional, then implement the authentication gate and protected shell. Loading shows a stable loading state; signed-out users see Clerk's sign-in experience; a signed-in user's sole Organization membership is activated automatically; zero or multiple memberships are denied before calling the protected API; and an active single-Organization user obtains the current token and runs `MeApi.get` through Effect. The client decodes both success and error envelopes before updating React.
11. Render the Tenant name and sign-out control on success. Handle unsupported multiple-Organization membership before the API call, 401 by returning to sign-in, 403 with the missing-organization/unauthorized state, 503 with a retry action, and malformed/unexpected responses with a generic safe failure.
12. Sign-out calls Clerk directly and clears protected UI state. The backend exposes no sign-in, refresh, or sign-out endpoint.
13. Document the required Clerk production configuration: disable public sign-up and self-service Organization creation, create the Pineapple Carpet Cleaning Organization operationally, and grant access only through explicit invitations. Treat these dashboard settings as deployment prerequisites rather than application code.

### Invariants and failure behavior

- Frontend authentication state alone never authorizes an API request.
- Clerk user and organization IDs are never accepted from request paths, queries, or bodies and are never returned by `/api/v1/me`.
- Tenant provisioning and User provisioning succeed or roll back together.
- An existing User is never moved between tenants by presenting another active organization.
- The steady-state identity path performs no database write or Organization display-data lookup. Every protected request still checks the user's current Organization membership count through Clerk because the signed token does not contain that count.
- Authorization headers, tokens, cookies, Clerk secret keys, and raw database errors never appear in logs or responses.

### Tests

- Through HTTP, cover missing, malformed, expired, bad-signature, unknown-key, and valid Clerk tokens using locally signed tokens and a test JWKS/Clerk boundary.
- Observe Clerk/JWKS transport failure returning 503 and unknown signing key returning 401.
- Observe a valid token without active organization returning 403.
- Observe a valid active-organization token returning 403 when Clerk reports zero, multiple, or mismatched Organization memberships, including when the user previously had access.
- Observe a Clerk membership lookup failure returning 503 rather than trusting the browser-side check.
- Send concurrent first `/api/v1/me` requests and observe one Tenant and User identity through subsequent API responses.
- Provision a new User into an existing Tenant while the Clerk organization-directory boundary is unavailable and observe success without a directory call.
- Present the same Clerk user with a different organization and observe 403 without changing the original authorized response.
- Exercise two tenant identities and prove neither request can resolve the other's internal context.
- Capture HTTP responses and structured logs for failed authentication and verify the presented token is absent.
- In rendered frontend tests, cover Clerk loading, signed out, automatic activation of one Organization membership, denial of zero or multiple memberships before the protected API, successful Tenant shell, 401, 403, retryable 503, malformed response, retry, and sign-out. Substitute only the Clerk SDK and HTTP boundaries.

### Verification

```text
make generate-check
make format-check
make lint
make test
make build
make docker-build
```

### Commit message

`Add Clerk-protected tenant application shell`

## Step 3 — Add encrypted provider-credential storage

### Outcome

Later Square and Meta services can persist and retrieve tenant-scoped credential bundles through a small server-only service. PostgreSQL, logs, API responses, and frontend artifacts contain no plaintext credential. Product documentation consistently describes hourly Square polling rather than webhook-first ingestion.

### Depends on

Steps 1 and 2.

### Files

Create or modify:

- `.env.example`
- `README.md`
- `go.mod`
- `go.sum`
- `db/queries/provider_connections.sql`
- `internal/store/` generated `sqlc` files
- `internal/store/provider_connections.go`
- `internal/credentials/keyring.go`
- `internal/credentials/vault.go`
- `internal/credentials/vault_test.go`
- `internal/service/provider_credentials.go`
- `internal/integration/provider_credentials_test.go`
- `internal/config/config.go`
- `internal/config/config_test.go`
- `internal/app/app.go`
- `docs/mvp.md`
- `docs/projects.md`

### Changes

1. Parse `CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID` and `CREDENTIAL_ENCRYPTION_KEYS`, where the latter is a JSON object mapping version IDs to base64-encoded 32-byte keys. Reject missing active ID, missing active key, malformed JSON/base64, duplicate/empty IDs, or incorrect key lengths before server startup.
2. Implement a credential vault using Go's standard-library AES-256-GCM. `Seal` serializes a provider-specific credential value to JSON, generates a cryptographically random nonce, encrypts under the active key, and returns ciphertext, nonce, and key version. `Open` selects the stored version and authenticates before decoding.
3. Bind ciphertext to its Tenant ID, provider, and key version as authenticated additional data so copied database values cannot be successfully opened under another tenant/provider context.
4. Add tenant-scoped `sqlc` queries and a store wrapper for saving and loading Provider Connections. Saving a successful connection upserts only the requesting Tenant/provider pair. Loading always predicates on Tenant ID and provider. No HTTP route is added.
5. Add a provider-credential service as the public server-side interface used by later OAuth projects. It seals before calling the store and opens only after a tenant-scoped load. Initial OAuth failure remains outside this service and creates no row.
6. Ensure `connected` writes contain all encryption fields, while `disconnected` may clear them. Do not invent provider-specific credential fields, refresh logic, OAuth attempt storage, or connection endpoints.
7. Document manual rotation: add the new key alongside the old one, select it as active, re-seal stored credentials through a future/admin operation, verify no rows reference the old version, then remove it. Project 1 does not automate re-encryption.
8. Update `docs/mvp.md` architecture, Square requirements, reliability language, and activation checks to use hourly canonical Payments/Refunds polling with `updated_at`, pagination, a fixed upper bound, overlap, idempotent upserts, persisted checkpoints, and bounded customer-linkage rechecks.
9. Update Project 2 in `docs/projects.md` to remove webhook ownership/acceptance criteria and use the same polling contract. Preserve one Meta Purchase event per Square payment and the original completion time/event ID semantics.

### Invariants and failure behavior

- Plaintext credentials never cross the store boundary.
- Every encryption uses a fresh nonce from `crypto/rand`.
- An unknown key version, changed authenticated context, tampered nonce/ciphertext, or invalid JSON returns a typed failure and no partial credential.
- Secret values are never formatted into errors or log attributes.
- One Tenant cannot load or overwrite another Tenant's provider credential.
- Key rotation is additive until every stored value has been re-encrypted; removing an in-use key is an operational error.

### Tests

- Save a synthetic credential through the service, reconstruct the service and vault with the same keyring, and observe an equal value through the public service read method.
- Verify persisted byte values and captured logs do not contain the plaintext token or refresh token. Direct database inspection is permitted only for this explicit at-rest acceptance requirement.
- Seal the same credential twice and observe different nonce/ciphertext while both open correctly.
- Observe failure for tampered ciphertext/nonce, unknown key version, wrong Tenant ID, wrong provider, and a keyring missing a referenced old key.
- Save Square and Meta credentials for one Tenant and verify provider separation; use a second Tenant to verify tenant isolation.
- Verify invalid keyring configuration prevents application startup without echoing key material.
- Verify the updated product documents contain no webhook-first Square ingestion requirement that contradicts `requirements.md`.

### Verification

```text
make generate-check
make format-check
make lint
make test
make build
make docker-build
```

### Commit message

`Add encrypted provider credential storage`

## Test strategy and traceability

| Requirement area | Step | Observable verification |
| --- | --- | --- |
| Stack, single service, Railway, migrations, CI (R1–R8) | 1 | Builds, migration run, HTTP health/static behavior, process shutdown, Docker and workflow configuration |
| Clerk and tenant authorization (R9–R16, R44–R45) | 2 | HTTP requests with locally signed sessions plus PostgreSQL-backed identity results |
| Initial website (R17–R20, R48) | 2 | Rendered user-visible states and a later deployed acceptance check |
| Durable persistence (R21–R22, R49) | 1–2 | PostgreSQL migration/integration tests and later deployed restart check |
| Credential security (R23–R26, R46) | 3 | Credential service round trip, raw encrypted storage inspection, restart, tamper, key-version, logs |
| Logging/privacy (R27–R30) | 1–3 | Captured structured logs and safe HTTP envelopes at each boundary |
| Background lifecycle (R31–R34, R47) | 1 | Supervisor cancellation and timeout through its public API; route inventory |
| Square polling contract documentation (R35–R42, R50) | 3 | Product-document review against the approved requirements |

Automated tests do not claim the final Railway/Clerk acceptance checks. Those require the production project, secrets, Pineapple Clerk Organization, and Kevin's invited account.

## Failure semantics and edge cases

- A deployment migration failure terminates the Railway pre-deploy container and leaves the previous release serving.
- A healthy Go process with unavailable PostgreSQL is not ready and returns 503 from `/health`.
- A first authenticated request may race another first request; database uniqueness and one transaction make both resolve to the same identity.
- A valid Clerk session without an active Organization is authenticated but forbidden.
- A previously provisioned Clerk user presenting another Organization remains bound to the original Tenant and receives 403.
- A Clerk signing-key transport failure is retryable 503; a token naming a key absent from a usable Clerk key set is invalid 401.
- Missing compiled assets, Clerk secrets, database URL, or valid encryption keyring prevent production startup.
- Background-loop failure is logged with its run ID; shutdown cancellation remains independent of an individual loop's return value.
- Credential decryption never falls back to another key when the stored version is absent.

## Full-feature verification

After all three commits and the required whole-feature cold review:

```text
make docker-up
make migrate
make generate-check
make format-check
make lint
make test
make build
make docker-build
```

Then perform the deployment checks when Railway and Clerk configuration are available:

1. Plan and apply `.railway/railway.ts`, provide the preserved Clerk and encryption variables, and generate the application's public domain. In Clerk, disable public registration and self-service Organization creation, create the Pineapple Carpet Cleaning Organization, and restrict membership to explicit invitations.
2. Confirm a failed CI check does not deploy and a deliberately failing migration in a disposable branch does not replace the serving release.
3. In a disposable branch/deployment, start the application in a deliberately unhealthy state and confirm Railway does not route traffic to it while the previous healthy release remains available.
4. Confirm an uninvited visitor cannot register, create an Organization, or obtain protected application context.
5. Invite Kevin to the Pineapple Carpet Cleaning Clerk Organization, sign in, confirm Mithril activates that sole membership without presenting an organization chooser, observe the protected tenant shell, and sign out.
6. Confirm an unauthenticated browser cannot load protected application context and `/api/v1/me` returns 401.
7. Restart or redeploy the service and confirm the internal Tenant/User state persists.

## Explicit assumptions and carried risks

- The Railway and Clerk projects, production domain, Organization, invited user, and secret values are external prerequisites unavailable in the repository. Implementation must report rather than fabricate any manual acceptance result that depends on them.
- Railway's generated public service domain and secret values remain operational configuration; `.railway/railway.ts` owns the project resources, GitHub check gating, service settings, and secret variable names.
- Clerk's invitation-only access and disabled self-service Organization creation are dashboard configuration; `README.md` must make both explicit release prerequisites.
- The frontend Clerk publishable key is safe browser configuration and may be supplied at Vite build time. No secret is accepted as a frontend build argument.
- Testcontainers requires Docker locally. GitHub CI may use its declared PostgreSQL service instead of starting another container, but both paths execute the same observable persistence cases.
- Organization names are copied only at first provisioning in Project 1. Automatic refresh is deferred.
- `provider_connections` exists before provider OAuth endpoints by design; Step 3 verifies its server-only storage interface with synthetic credentials.

## Deferred and out of scope

- Square/Meta OAuth routes, callback state, token refresh, disconnection UI, and provider-specific credential schemas.
- Square payments, refunds, customers, polling checkpoints, overlap duration, and customer-linkage retry policy.
- Meta conversion delivery, reporting, dashboard data, and provider-specific background loops.
- Generic job queues or schedulers, separate workers, Redis, multi-tenant-per-user access, public signup, and tenant administration.
- Automated credential re-encryption and key retirement tooling.

## Upstream impact

- `requirements.md`, `api.md`, `data-models.md`, and `high-level-design.md` already reflect the approved stack, Clerk tenancy, Railway pre-deploy migrations, provider-credential model, and in-process lifecycle.
- Step 3 intentionally updates `docs/mvp.md` and `docs/projects.md` to resolve their stale webhook-first Square language, as required by R50.
