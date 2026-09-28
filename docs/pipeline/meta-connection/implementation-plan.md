# Implement Meta connection and asset selection

> This is the original approved implementation plan. The later Project 3 contract in
> `docs/mvp.md`, `docs/projects.md`, and `docs/api.md` supersedes its dataset-selection
> and reconnection details: Flywheel creates and reuses its own dataset, and Kevin
> selects only an ad account. The implementation follows the updated contract.

Meta's current [Business SDK schema](https://github.com/facebook/facebook-business-sdk-codegen/blob/main/api_specs/specs/Business.json)
lists `POST /{business}/ads_dataset` with required `name` and optional
`ad_account_id`, plus `GET /{business}/ads_dataset`. Its
[AdsPixel SDK](https://github.com/facebook/facebook-python-business-sdk/blob/main/facebook_business/adobjects/adspixel.py)
lists the `shared_accounts` edge for ad account association; whether that edge
accepts every newly created AdsDataset ID needs live verification. The
[Marketing API SDK](https://github.com/facebook/facebook-php-business-sdk)
calls for `ads_management` to manage advertising assets; the existing login
configuration also requires `business_management` for business inventory.
These provider-owned sources support the updated creation path. A live Meta
business authorization and dataset creation have not yet been run, so actual
permission grants and dataset behavior must still be checked in Kevin's Meta
business. The retired offline event set API is not used.

## Goal and scope

Implement the connection portion of Project 3: Kevin authorizes Meta through the
website, chooses an ad account and dataset, sees durable connection state, and can
reconnect when authorization becomes unusable. This is a backend-only feature.

Approved product contracts are `docs/mvp.md`, `docs/projects.md`, `docs/api.md`, and
the application foundation. This plan is self-contained; ignored pipeline artifacts
are planning evidence, not implementation dependencies.

Implement:

- `POST /api/v1/connections/meta/authorize`
- `GET /oauth/meta/callback`
- `GET /api/v1/connections/meta/assets`
- `PUT /api/v1/connections/meta/selection`
- Meta connection state and the approved response shape for
  `GET /api/v1/connections`.

Do not edit `web/src`, implement Square integration, CAPI delivery, Insights
reporting, dashboard aggregation, tracking activation, provider asset creation or
sharing, a disconnect endpoint, or a background credential-refresh scheduler.
Reuse the foundation Provider Connection and encrypted credential service. Reserve
migration `000003` for this feature; leave `000002` available to the Square branch.

## Implementation overview

Existing code provides Clerk-derived internal tenant identity, Echo routing,
PostgreSQL/sqlc stores, a Provider Connection per tenant/provider, AES-256-GCM
credentials, safe error envelopes, and application lifecycle. It has no connection
endpoints or Meta client. The proposed feature adds:

```text
Authenticated browser → POST authorize
└── handler → MetaConnectionService → hashed OAuth attempt in PostgreSQL
    → Facebook Login for Business authorization URL + browser-binding cookie

Meta redirect → public callback
└── claim attempt → code exchange → token inspection → business identity
    → short store transaction → existing credential service + transaction-bound store
    → replace credentials, rotate generation, clear selection → safe redirect

Authenticated browser → GET assets / PUT selection
└── credential service decrypts current token → inspect token at Meta
    → paginated owned/shared asset reads → validate selected pair
    → generation-conditional persistence → approved JSON

Authenticated browser → GET connections
└── safe tenant-scoped database metadata → connection-state projection → approved JSON
```

The user approved these decisions:

1. Facebook Login for Business with a business integration system user (BISU) token.
   No personal-user-token fallback or invented refresh-token grant.
2. Use the existing `provider_connections` row for credentials, state, and selected
   assets. Only short-lived OAuth attempts receive a new table.
3. Successful reconnection always clears selected assets. Failed reconnection
   preserves existing usable connection state.
4. A selected dataset must be accessible and already linked to the selected account.
5. Credential maintenance occurs during asset operations. Connection-state reads
   use local expiry and last known state and do not call Meta.

There is no interface artifact: frontend routes, redirects, and JSON shapes are
already approved in `docs/api.md`; this plan adds no frontend implementation.

## Commit boundary

Use **one implementation step and one commit**. Schema, credential concurrency,
OAuth, and asset selection are one end-to-end connection feature. Keeping them
together allows contract-derived HTTP verification and rollback of the complete
behavior. There is no independently useful intermediate feature requiring another
commit boundary. The per-commit cold review covers the full feature; no separate
integration review is required for this single-commit plan.

## Step 1 — Implement the complete Meta connection backend

### Outcome and dependencies

All five HTTP routes implement the contracts below against durable tenant-scoped
state and a real Meta HTTP adapter. Tests replace Meta at the network boundary.
Depends on the existing foundation only; no Square work or live Meta account is
needed for implementation or fixture-based verification.

### Files

Create:

- `db/migrations/000003_meta_connection.up.sql`
- `db/migrations/000003_meta_connection.down.sql`
- `db/queries/meta_connections.sql`
- `internal/store/meta_connections.go`
- `internal/store/meta_connections.sql.go` (generated)
- `internal/meta/client.go`
- `internal/meta/oauth.go`
- `internal/meta/assets.go`
- `internal/meta/errors.go`
- `internal/service/meta_connection.go`
- `internal/service/connections.go`
- `internal/handler/meta_connection.go`
- `internal/handler/connections.go`
- `internal/config/meta.go`
- `internal/config/meta_test.go`
- `internal/app/meta.go`
- `internal/integration/meta_connection_test.go`
- `internal/integration/meta_connection_helpers_test.go`
- `internal/integration/meta_connection_concurrency_test.go`
- `internal/integration/meta_migrations_test.go`

Modify:

- `.gitignore` — ignore pipeline Markdown except final implementation plans.
- `.env.example` — document the four optional-as-a-group Meta configuration keys.
- `README.md` — configuration, external Meta setup, callback routing, revocation,
  last-known-state behavior, and manual live acceptance prerequisites.
- `.railway/railway.ts` — preserve the four Meta configuration variables alongside
  the existing externally managed secret/configuration values; do not deploy.
- `sqlc.yaml` — include both foundation and Meta up migrations in schema input.
- `db/queries/provider_connections.sql`
- `internal/store/provider_connections.go`
- `internal/store/provider_connections.sql.go` and `internal/store/models.go`
  (regenerate; include other existing generated output only if sqlc changes it).
- `internal/service/provider_credentials.go`
- `internal/service/errors.go`
- `internal/httpapi/router.go`
- `internal/httpapi/errors.go`
- `internal/config/config.go`
- `internal/app/app.go`
- `docs/pipeline/meta-connection/implementation-plan.md` — this final tracked plan.

No new module dependency or lockfile change is planned. Use Go's standard HTTP,
JSON, random-number, hashing, and HMAC facilities plus existing dependencies.
Keep new provider logic out of shared routing/configuration/composition files.

### Changes

1. Add migration `000003` implementing the storage contract below, plus a reversible
   down migration. Update `sqlc.yaml` to explicitly list the two up migrations; do
   not reference a nonexistent `000002` file. Add tenant-scoped queries and regenerate.
2. Extend existing credential records/load metadata with generation. Add immutable
   `ProviderCredentialService.WithStore`, returning a wrapper that shares the vault
   and uses the supplied store. Allow store-internal construction from a transaction.
   Preserve the existing service API and Square credential behavior.
3. Implement the Meta store's attempt claim/replace, callback transaction, safe
   metadata reads, and generation-conditional writes. Keep PostgreSQL and generated
   query details inside stores. Distinguish stale-operation outcomes from outages.
4. Implement the concrete Meta HTTP adapter according to the network contract below.
   Keep wire DTOs and raw provider data inside the adapter. Use a transport/base-URL
   injection only for external-boundary tests; production origins remain fixed.
5. Implement Meta service operations in the approved call hierarchy. Reuse the
   credential service for all sealing/opening. Do not use mocked stores or services
   to make tests pass. Concrete internal dependencies are sufficient; do not create
   interfaces solely for internal mocking.
6. Implement strict handlers, per-attempt OAuth cookies, safe redirects, connection
   projection, and stable error mapping. Add the public callback separately from
   protected API registration and before the SPA fallback.
7. Add `config.Meta` and a small app composition helper. Extend Railway's preserved
   variable declarations and setup documentation without publishing or supplying
   secrets. Existing `/health`, `/api/v1/me`, static routes and unconfigured startup
   must remain usable.
8. Add the contract-derived tests in the matrix below while implementing their
   respective HTTP flows. Run all verification, inspect the complete tracked and
   untracked diff, and immediately request the required cold implementation review.
   Commit only at the explicit user approval checkpoint.

### Storage contract

`meta_oauth_attempts` contains:

| Column | Definition |
| --- | --- |
| `tenant_id` | UUID primary key, references `tenants(id)` with `ON DELETE RESTRICT`. |
| `state_hash` | Non-null unique `bytea`, exactly 32 bytes. |
| `browser_binding_hash` | Non-null `bytea`, exactly 32 bytes. |
| `created_at` | Non-null `timestamptz`, default `now()`. |
| `expires_at` | Non-null `timestamptz`, greater than `created_at`. |
| `consumed_at` | Nullable `timestamptz`; when present, at least `created_at` and before `expires_at`. |

One row per tenant represents only its latest attempt. Store SHA-256 digests of
independent 32-byte random state and browser-binding secrets. Replace resets expiry
and consumption and does not touch the existing connection. Attempt lifetime is
10 minutes. Claim is one atomic conditional update returning its tenant. Failed
provider exchange still consumes the attempt; another authorization must start.

Extend `provider_connections` with:

- `credential_generation uuid NOT NULL DEFAULT gen_random_uuid()`.
- Nullable text fields `meta_ad_account_id`, `meta_ad_account_name`,
  `meta_ad_account_currency`, `meta_ad_account_timezone`, `meta_dataset_id`, and
  `meta_dataset_name`.
- Named constraints requiring zero or all six selection fields, nonempty IDs when
  present, and all six null for non-Meta providers. Reuse existing tenant/provider
  uniqueness and status constraints. Do not introduce `selection_required` as a
  stored status, asset tables, globally unique asset IDs, or a second connection.

The encrypted Meta bundle contains `access_token` and `system_user_id`.
`external_account_id` holds verified `client_business_id`.
`credentials_expires_at` holds the earliest positive provider token/data-access/
exchange deadline, or null for explicitly verified authorization with no finite
deadline. During later inspection, do not discard a previously known finite
deadline just because a field is missing or zero; preserve the earliest known
deadline for that credential. Reconnection establishes new lifetime metadata.

General credential Save rotates generation and clears any Meta selection in its
upsert. Credential and generation are loaded from the same row. Disconnect rotates
generation and clears credentials/Meta selection so in-flight calls cannot restore
state. Pure effective-expiry updates do not rotate generation or revive an
invalidated connection.

`MetaConnectionStore.CompleteAuthorization` opens a short transaction, locks the
attempt row, verifies its state digest, consumed marker and deadline, and invokes
a save callback with a transaction-bound Provider Connection store. The service
calls `credentialService.WithStore(txStore).Save` inside that callback; the store
commits or rolls back. Do not hold locks during Meta network calls. New attempts
and completion serialize on the attempt row, so superseded callbacks cannot save.

Selection, expiry updates and invalidation predicate on tenant, Meta provider,
credential generation and appropriate current status. Selection additionally
requires unexpired credentials at write time. Recheck attempt/token/selection
deadlines with a fresh clock after database waits, inside the transaction, and
roll back operations that expired while waiting. A stale generation never changes the
replacement connection. Validate current generation/status/expiry before returning
an asset success, including when an operation spans expiry or invalidation.

Rollback drops the attempts table and the added constraints/columns without
removing existing credentials. Reapplying leaves any existing Meta connection in
`selection_required` until assets are selected again.

### Meta network contract

Pin Graph/Facebook dialog version `v25.0`, centralizing the version constant.
Production URLs are `https://graph.facebook.com/v25.0` and the corresponding
`https://www.facebook.com/v25.0/dialog/oauth`. No request may create assets,
share assets, read Insights, or post CAPI events.

| Operation | Provider request and validation |
| --- | --- |
| Authorization URL | App ID, `config_id`, configured `redirect_uri`, `response_type=code`, random state. No secret/token/scope list in the browser URL. |
| Exchange | GET `/oauth/access_token` with app ID, app secret, code, identical redirect URI. Require nonempty access token; handle optional finite `expires_in`. No automatic retries. |
| Inspect | GET `/debug_token?input_token=...`, authenticated with this app's access token. Require matching app ID, explicit validity, token subject, scopes and explicit nonnegative `expires_at`. Optional `data_access_expires_at` must be a valid nonnegative integer when present. Malformed/missing required data is a provider failure; explicit invalidity is unusable authorization. |
| Identify | GET `/me?fields=id,client_business_id` with BISU token; require numeric nonempty IDs and a subject consistent with inspection. Store the client business ID, not the operator's portfolio or selected account ID. |
| Accounts | GET `/{businessID}/owned_ad_accounts` and `/client_ad_accounts`, fields `id,name,currency,timezone_name`. Follow all pages; validate IDs/required display metadata. Map `timezone_name` to public `timezone`. |
| Datasets | GET `/{businessID}/owned_pixels` and `/client_pixels`, fields `id,name,is_unavailable`. Follow all pages; omit explicitly unavailable datasets and validate required metadata. |
| Account relationship | GET `/{adAccountID}/adspixels`, fields `id,name,is_unavailable`; follow all pages and require selected dataset membership. |

Required scopes: `ads_read`, `business_management`, `pages_read_engagement`, and
`pages_show_list`. The latter permissions are documented production/dependency
requirements; do not add Page behavior. Extra granted permissions do not cause
failure. Inspect scopes at callback and before each asset operation. If any
required grant disappears, mark only the current generation `needs_reauthorization`.

Use bearer headers for Graph calls and `appsecret_proof` (HMAC-SHA256 of the bearer
token keyed by the app secret). The app access token used for inspection may be
constructed server-side as the documented app-ID/app-secret form. Do not log
sensitive exchange/inspection query parameters or raw `url.Error` values.

HTTP client: explicit no-redirect policy, 10-second per-call timeout, context-aware
30-second operation budget for multi-call work, 2 MiB maximum provider response,
closed bodies, strict required-field validation. Never follow a redirect that
could forward credentials. No automatic retry/backoff system is needed here.

Pagination stops only when `paging.next` is absent; empty pages may have successors.
Validate next-link origin and exact versioned edge path, extract only its `after`
cursor, and rebuild the URL from trusted parameters. Reject missing/repeated
cursors, unexpected origins/paths/userinfo/fragments, malformed pages and oversized
responses. A failed page fails the entire operation. Deduplicate owned/shared
overlap and return deterministic ID order; do not persist discovery cursors/cache.

### HTTP contracts and failure behavior

All protected requests derive tenant identity from Clerk middleware. Never accept a
tenant ID or provider credentials from callers. Use bounded request bodies; decode
one JSON object, rejecting null, unknown fields, wrong types and trailing JSON.
Authorize accepts `{}` only. Selection requires two nonempty IDs; bound each to
128 characters and validate ad account `^act_[0-9]+$`, dataset `^[0-9]+$`.

Authorization sets a host-only, HttpOnly, SameSite=Lax cookie scoped to
`/oauth/meta/callback`, Secure for HTTPS, with 10-minute expiry, only after the
attempt write succeeds. Use a cookie name containing the attempt's state digest
so completion of an older callback cannot delete a newer attempt's binding cookie.
The cookie value is the separate random binding secret. Retire only the cookie
for a claimed callback. No secret is stored in plaintext in the attempts table.

The callback is public and rejects duplicate/ambiguous state/code/error parameters,
missing/mismatched browser binding, expired attempts and replay. Claim a bound
attempt even for provider denial or missing code, then fail safely. Callback
responses always set `Cache-Control: no-store` and `Referrer-Policy: no-referrer`.
Authorization responses also use `no-store`.

Success redirects with 303 to
`/connections?provider=meta&result=authorized`; every callback failure redirects to
`/connections?provider=meta&result=failed&code=authorization_failed`.
No raw code/state/provider error, arbitrary return URL or token reaches these URLs.
Successful callback atomically replaces credentials and clears selection; failed
initial callback creates no connection, and failed reconnect preserves prior state.

Asset retrieval returns `200 {"ad_accounts": [...], "datasets": [...]}` with
non-null arrays, including genuine empty inventory. Selection re-reads current
inventory, checks both selected IDs and the account/dataset link, and writes the
complete pair with provider metadata. Return the exact selected-asset objects from
`docs/api.md`, with `status: connected`. Repeating selection has the same public
result. Invalid selection and provider failures preserve the previous pair.

| Condition | JSON result and state effect |
| --- | --- |
| Invalid/missing Clerk authentication | Existing 401/403; no Meta calls or mutation. |
| Malformed request | 400 `invalid_request`. |
| Absent/disconnected/expired/invalidated connection or superseded operation | 409 `connection_not_ready`. |
| Confirmed target-token invalidity (resource Graph 190/102, or valid inspection explicitly reporting invalid) | Generation-conditional `needs_reauthorization`, then 409 `connection_not_ready`. |
| Missing required scopes or connection-wide business inventory permission denial | Generation-conditional `needs_reauthorization`, then 409 `connection_not_ready`. |
| Selected asset missing/inaccessible/unavailable, or pair unlinked | 409 `asset_unavailable`, previous selection preserved. |
| Meta timeout, rate limit, 5xx, malformed data, unexpected errors, or app-auth/configuration failure | 503 `provider_unavailable`, prior state preserved. |
| Database failure | 503 `service_unavailable`; atomic rollback where applicable. |
| Unexpected internal/decryption failure | 500 `internal`; do not mislabel as remote revocation. |

Do not classify all Graph `OAuthException` responses as revoked tokens. Numeric
codes and request context distinguish application authentication, target-token
authentication, throttling, and asset permissions. In particular, code 190 from
app-authenticated `/debug_token` is not evidence the inspected tenant token is bad.
Unexpected provider descriptions remain private. Extend the existing central
error renderer using typed safe errors for the additional contract codes; preserve
the foundation envelope and request ID.

`GET /api/v1/connections` uses safe stored metadata without decryption or Meta calls:

- Meta status precedence: absent/disconnected; then needs-reauthorization or known
  expiry; then selection-required without a pair; otherwise connected.
- Selected account/dataset objects come from stored snapshots or are null. Retain
  known snapshots while reauthorization is needed; successful reconnect clears them.
- Meta `last_reported_at` is null and `reporting_status` is `not_started`.
- Square's generic stored status is returned when present, otherwise disconnected.
  `merchant_name` and `last_synced_at` are null; `sync_status` is `not_started`.
  Do not validate, refresh, or mutate Square credentials.
- Tracking is `inactive` with null `started_at` in this branch. Keep composition in
  one small place for the owning projects to extend later.

Remote revocation is detected on the next asset operation, not in the local read.
Known expiry is honored even when Meta is unavailable. There is no refresh token,
proactive validation loop or automatic credential renewal.

### Configuration and wiring

Add `META_APP_ID`, `META_APP_SECRET`, `META_LOGIN_CONFIG_ID`, `META_REDIRECT_URI`.
All absent leaves Meta unconfigured; partial/invalid settings fail startup without
printing values. Validate numeric app/config IDs, a nonempty secret, and a URI
with no userinfo/query/fragment and exact callback path. Require HTTPS except
explicit HTTP loopback in development. Never build callback URLs from Host headers.

Register all five routes in application wiring. Unconfigured Meta authorization
and live-provider operations return safe 503; callback fails safely. Local connection
reads still work. Preserve existing test construction with absent optional Meta
dependencies; the production app must wire the complete route set, configured or
not. The callback must never fall through to the SPA.

Document four preserved Railway variables; do not apply infrastructure changes.
Local OAuth callbacks must reach the Go port because the frontend Vite proxy is
outside scope. Production requires the actual app configuration and approval;
unconfigured startup is development support, not successful production acceptance.

### Contract-derived tests

Create a reusable external-boundary harness: disposable migrated PostgreSQL,
the real router/middleware/services/stores/vault, locally signed Clerk sessions
and existing Clerk boundary doubles, a test clock, and a Meta `httptest.Server`.
Create business identity through `/api/v1/me`; establish Meta credentials through
the actual authorize/callback HTTP flow. Rebuild dependencies against the same
database for restart tests. Do not mock handlers, services, stores or encryption.
Assertions use HTTP responses, provider-boundary observations and captured logs,
not private functions, generated queries, or direct database reads.

| Requirement / scenario | Observable verification |
| --- | --- |
| Authentication and input validation | All protected routes reject missing/invalid sessions before Meta calls. Invalid authorize/selection bodies and malformed IDs return the correct envelope. Two tenants cannot use each other's state/cookies or affect their connection. Caller tenant fields are rejected. |
| Authorization URL and browser binding | URL has correct provider/config/callback/state and no secret; cookie flags/path/lifetime are correct. Initiation alone remains disconnected, and initiating reconnect leaves an existing connection intact. Callback without bearer succeeds only with valid bound state. |
| OAuth success and durable credentials | Complete callback, observe selection-required; reconstruct app and retrieve assets with the same synthetic token at the Meta server. Token/app secret never appears in public JSON, redirect or captured logs. |
| Callback failure and single use | Denial, missing/duplicate parameters, tampered/missing state or cookie, 10-minute expiry, repeat and concurrent callbacks all fail safely. A claimed callback followed by provider failure cannot be replayed. No failed initial callback creates usable state. |
| Token integrity and metadata | Wrong app ID, missing scopes, invalid flag, missing/malformed expiry, non-business identity, mismatched subject, malformed exchange and transient failure produce safe callback failure. Explicit non-expiring BISU is accepted; a finite earlier data-access deadline takes precedence. |
| Pagination and inventory | Accounts and datasets from owned/shared edges, duplicates, multiple pages, empty pages with successors, genuinely empty arrays, missing metadata, unavailable pixels, repeated cursors, foreign next URLs, redirect responses and failed later pages. No arbitrary host receives credentials and no partial inventory returns 200. |
| Selection | Accessible linked pair succeeds with provider metadata; repeated request is idempotent; missing/unavailable/unlinked pair returns asset-unavailable; malformed IDs return invalid-request. Failed selection keeps the prior pair; successful changed selection is visible through GET connections and after reconstruction. |
| Maintenance and recovery | Clock advance beyond known expiry changes GET state without Meta calls. Expired/invalid tokens and scope loss during asset operations persist needs-reauthorization; outages/throttling/malformed inspection/app-auth errors preserve prior state. Successful reconnect clears selection; failed reconnect preserves prior state, including after reconstruction. |
| Callback supersession | Pause the old callback at Meta, initiate a newer attempt, resume the old response: it cannot install credentials or delete the newer binding cookie. Complete the newer attempt successfully. Test simultaneous callback claims. |
| Credential replacement races | Pause selection or asset-read request at Meta; complete reconnection; resume old request. It cannot attach old assets or return success for replaced credentials. An old token-invalid response cannot invalidate the new token. Two tenants' races remain isolated. |
| Connection response | Exact square/meta/tracking shape, null unavailable details, status precedence and unstarted fields. GET makes no provider request, even with Meta down. Existing Square credential behavior and `/api/v1/me` remain intact. |
| Storage failure and rollback | Cause a real disposable database-boundary failure during callback persistence and selection; observe safe outcomes and unchanged previous state through HTTP after recovery. Do not replace the store with a mock. |
| Migration lifecycle | Apply foundation then `000003` without `000002`, apply Up again, exercise full HTTP connection, roll back only `000003` in the disposable database, reapply, reconstruct app and observe usable credentials with selection-required. Observe through HTTP, not table inspection. |
| Configuration/application routing | No Meta config starts foundation and exposes safe route behavior; incomplete/invalid settings reject startup without values. Fully configured real application assembly registers protected endpoints and the public callback. Existing health/static/404 behavior passes. |
| Privacy | Capture successful and failing API bodies, headers/redirects and structured logs. Deny synthetic access tokens, app secrets, codes, cookies, raw errors and state outside its explicitly required authorize URL. Verify errors use request IDs and stable safe messages. |

Use channels at the Meta network boundary to coordinate races, not sleeps or
private-state assertions. Existing foundation encryption-at-rest tests remain
unchanged; this feature verifies credential persistence through subsequent provider
calls. Schema setup/teardown is permitted at the database system boundary, while
behavior assertions use the exposed read paths.

### Verification

After implementation, run these required checks once, repeating only when changes
or failures justify it:

```sh
make verify
go test -race ./internal/integration -run 'TestMeta|TestConnections'
git diff --check
git diff --exit-code -- web/src
```

`make verify` covers sqlc generation consistency, formatting, Go vet, frontend lint
and type checking, Railway type checking, Go/frontend tests, application builds,
and Docker build. It uses the repository's non-secret test Clerk publishable key.
The focused race run covers the new concurrency-sensitive integration tests.
Name those tests with `TestMeta` or `TestConnections` so the command executes them.

Docker/testcontainers and local tooling are required; request the necessary sandbox
access rather than skipping blocked checks. Record exact failures under QUESTIONS
if unresolved. Do not silently claim a skipped test passed. Live OAuth and external
Meta setup cannot be certified with the synthetic network boundary.

### Commit message

`Add Meta OAuth connection and asset selection`

## Provider sources and carried risks

Official documentation researched 2026-09-25:

- [Facebook Login for Business](https://developers.facebook.com/documentation/facebook-login/facebook-login-for-business): BISU suitability, prerequisites, manual config-ID login, client business identity.
- [CAPI integration template](https://developers.facebook.com/documentation/facebook-login/facebook-login-for-business/conversions-api-integration-template/): BISU exchange, owned/shared dataset discovery, permissions and external setup.
- [Manual login](https://developers.facebook.com/docs/facebook-login/guides/advanced/manual-flow/), [token inspection](https://developers.facebook.com/docs/graph-api/reference/debug_token/), and [secure requests](https://developers.facebook.com/docs/graph-api/guides/secure-requests/): protocol, validation and HMAC proof.
- [Owned accounts](https://developers.facebook.com/documentation/ads-commerce/marketing-api/reference/business/owned_ad_accounts), [shared accounts](https://developers.facebook.com/documentation/ads-commerce/marketing-api/reference/business/client_ad_accounts), [AdAccount](https://developers.facebook.com/docs/marketing-api/reference/ad-account/), and [account pixels](https://developers.facebook.com/docs/marketing-api/reference/ad-account/adspixels/): inventory fields and asset relationship.
- [Permissions](https://developers.facebook.com/docs/permissions/), [Marketing API access](https://developers.facebook.com/docs/marketing-api/access/), and [versions](https://developers.facebook.com/docs/graph-api/changelog/versions/): scope dependencies, app review and supported versions.
- [Pagination](https://developers.facebook.com/docs/graph-api/results/) and [errors](https://developers.facebook.com/docs/graph-api/guides/error-handling/): complete inventory and failure classification.

Meta's older platform guide lists broader ads-management permissions; use the
approved newer BISU-template approach and confirm permissions in the actual app.
Meta pages also differ on access-tier call thresholds; deployment must follow the
current app dashboard. Neither fixture tests nor reading an asset proves CAPI
delivery acceptance. The later controlled test event is explicitly outside scope.

Before production use, configure the operator/client portfolios, app/login
configuration and scopes, delegated asset access, allowed callback, applicable
Business/Tech Provider verification and App Review, privacy/data-deletion setup,
and Meta Connected apps revocation instructions. Once available, manually verify
authorization, paginated assets, selection, restart persistence, revocation and
reconnection in the deployed backend. Do not send Purchase events for this task.

## Pipeline bookkeeping and upstream impact

The user approved stages 5 and 6. No public API or product contract is amended.
Intermediate data/design/research/metaplan Markdown remains ignored. Only this
implementation plan is tracked alongside intentional `.gitignore` changes.

Before stage 8, report the exact current working tree. The known planning changes
are `.gitignore` and this plan; ask the user to authorize carrying these into the
single implementation commit as part of the reviewed-plan checkpoint. Do not
discard unrelated work or assume later changes belong to this feature. Record the
actual current HEAD as feature base in the local metaplan immediately before build.
There is no supplied tracker issue, so no external status mutation is required.

### Implementation placement clarification

The existing app/router tests remain unchanged and run in full verification.
Production application assembly and route behavior are exercised through HTTP in
`internal/integration/meta_connection_test.go` so these tests use the real database
and application composition instead of replacing internal collaborators.
