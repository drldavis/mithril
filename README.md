# Mithril

Mithril connects completed Square payments to Meta and reports attributed revenue. This repository contains one React/Vite frontend and one Go service that serves both the frontend and the JSON API.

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

## Frontend development with HTTP mocks

Run `npm run dev:mock --prefix web` to preview provider connections without running Go or PostgreSQL. Open the local URL printed by Vite and sign in through the real Clerk development instance. The existing Clerk publishable key in the root `.env.local` and a user with exactly one Organization membership are still required. This mode does not provide a fake login or bypass the organization gate.

The Vite development server responds to application HTTP requests with synthetic Pineapple Carpet Cleaning data, including `/api/v1/me`. Provider authorization navigates back to the local Connections page using a simulated success URL; no Square or Meta credentials are requested. Choosing Meta assets updates the synthetic connection for that server session. The UI and Effect clients use the same requests and runtime decoding as the real backend.

Select a scenario before starting the server, for example:

```sh
MITHRIL_MOCK_SCENARIO=setup npm run dev:mock --prefix web
```

| Scenario | Behavior |
| --- | --- |
| `current` (default) | Both providers connected, with deterministic freshness and active tracking. |
| `setup` | Disconnected providers; exercise both authorization returns and Meta selection. |
| `reauthorization` | Both providers need reconnection. |
| `empty-assets` | Meta is authorized but has no selectable assets. |
| `provider-unavailable` | The first authorization request fails temporarily; retry succeeds. |
| `malformed-response` | Connection decoding fails safely. |

Restart the server to reset synthetic changes or select a different scenario. This is local, synthetic data shared by browser tabs using that mock server; it is not a tenant authorization service. The server binds to loopback. Real Clerk requests are never mocked.

Use `npm run dev --prefix web` to return to the real API proxy. Mock behavior exists only in the explicitly selected Vite development mode; production has no fallback to fixtures. A build using `--mode mock` is rejected. Run `npm run verify:mock-boundary --prefix web` to verify production artifact exclusion, mock-build rejection, explicit mock responses, and propagation of an ordinary backend failure without fixtures. The check creates temporary output and loopback servers and cleans them up afterward.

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
