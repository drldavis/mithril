# Implement backend Square integration

Status: approved by the user after cold critique passed with no concrete findings.
One implementation step maps to one commit. Implementation and verification are complete; cold implementation review passed. The user approved the implementation commit on 2026-09-30.

## Goal and scope

Project 2 makes a tenant's completed Square payments and current customer contact
candidates available to later Meta delivery and coverage consumers. Implement Square
OAuth/reconnection, connection status, hourly all-location Payments polling,
idempotent durable facts/eligibility, customer rechecks, and a server-side consumer
contract. Follow docs/mvp.md, docs/projects.md, docs/api.md, this feature's approved
requirements, and the existing foundation. Requirement references below are R1–R43
from docs/pipeline/square-integration/requirements.md.

This plan is self-contained; ignored intermediate planning artifacts are not needed
to implement it. The user approved data models and high-level design, including the
completion-time exception described below. docs/foundation/implementation-plan.md
is the only foundation document present; use the existing foundation code as evidence
where its linked intermediate documents are absent.

Non-goals: web/src changes, Meta integration, Meta normalization/hashing, conversion
sending or retries, reporting, dashboard aggregation, refunds, full provider-object
persistence, webhooks, historical bulk import, new browser activation/disconnect/sync
endpoints, operational test runners, and deployment. No extra provider abstraction,
queue, worker service, location table, customer table, or delivery-state table.

## Implementation overview

Existing: Echo/Clerk tenant authentication, PostgreSQL and sqlc, Provider Connection,
ProviderCredentialService with encrypted credentials, and cancellable background
supervisor. Proposed: Square handlers/services/store and a small net/http provider
client, assembled in the existing app.

```text
Authenticated authorize -> attempt row + browser cookie -> Square authorization URL
Public callback -> cookie/state validation -> atomic attempt consumption
  -> tenant lock -> Square code exchange -> foundation encrypted credential save
GET connections -> metadata-only PostgreSQL read -> approved browser JSON
Supervisor startup/hourly tick -> each connected tenant -> tenant lock
  -> load/refresh credentials -> discover locations -> one bounded update window
  -> each location/all cursors -> persist completed facts -> transient Customer lookup
  -> hourly pending/waiting rechecks -> checkpoint only after complete success
Trusted server consumer -> persisted payment facts OR live Payment/Customer preparation
Trusted future pilot caller -> explicit activation or isolated controlled-test preparation
```

One commit keeps migration 000002, credential concurrency, and its dependent ingestion
and HTTP behavior together. Splitting horizontal scaffolding would add a checkpoint
without an independently useful completed feature. All tests land with the behavior
they describe. One complete-feature implementation review is required; no additional
multi-commit integration review is needed.

## Authoritative implementation decisions

### A. Minimal persistence and tenant ownership

Reserve `000002_square` for all changes below; do not edit migration 000001. Add an up
and down migration. Down removes only Square additions, never foundation data/tables.
Use the existing unique (tenant_id, provider) connection and external_account_id for
the Square merchant. Do not duplicate tenant IDs or credential metadata in payments.

| Table/owner | Fields and constraints |
| --- | --- |
| New square_oauth_attempts | state_hash bytea PK, exactly 32 bytes; tenant_id UUID FK tenants with restricted deletion; expires_at timestamptz required; expiry index |
| Existing provider_connections | square_payment_checkpoint_at, square_last_synced_at, square_tracking_started_at: nullable timestamptz; square_sync_failed boolean required default false; square_known_location_ids text[] required default empty; square_merchant_name nullable text |
| New square_payments | connection_id UUID FK provider_connections with restricted deletion; square_payment_id nonempty text; square_location_id nonempty text; provider_updated_at required timestamptz; amount_minor required bigint; currency required three-uppercase-letter text; completed_at required timestamptz; eligibility required text; eligibility_reason nullable only for eligible |

Payments use PK(connection_id, square_payment_id). No extra payment UUID. Add a partial
index on (connection_id, completed_at, square_payment_id) for pending/waiting_customer.
Validate eligibility/reason combinations listed in section E. Keep observed location
IDs unique, nonempty, and nonnull by normalizing all store writes and rejecting invalid
elements; use straightforward SQL constraints where expressible without auxiliary
schema objects. Default Square columns on Meta rows remain empty/null/false.

Every payment read/write joins or checks provider_connections for tenant_id AND
provider='square'; a supplied payment/connection ID is not authorization. Preserve
all Square columns on credential saves/reconnect. No stored customer ID, email, phone,
hash, full JSON, per-location checkpoint, pagination cursor, per-payment due timestamp,
lookup history, retry counter, delivery state, or completion-source flag.

### B. Tenant session and foundation credential reuse

A store-owned WithTenantSession leases a PostgreSQL connection and obtains a session
advisory lock keyed by a stable hash of tenant UUID and the Square namespace. This
works before an initial connection row exists. Hash collision only serializes tenants.
Workers try once and skip when busy; interactive operations wait at most two seconds.

ALL protected writes, including credential saves, use that same leased connection.
Broaden NewProviderConnectionStore to the existing DBTX type; construct the existing
ProviderCredentialService over the scoped store and existing vault. Keep pgx/generated
query types within the store boundary. Use concrete service/store composition; do not
introduce interfaces solely to mock internal collaborators.

Hold the advisory lock across network work but never a SQL transaction. Use short
transactions where writes must be atomic. Unlock with a fresh two-second cleanup
context on every exit. If unlock cannot be confirmed, discard/close the session;
never return it to the pool still locked. Loss of the session must prevent a stale
worker from writing through another connection. Serialize sync, refresh, reconnect,
activation, and live/test preparation under this lock. Add only narrow foundation
metadata reads and needs_reauthorization mutation, without exposing ciphertext to
status consumers or implementing a second credential service.

### C. HTTP and OAuth

Preserve docs/api.md exactly:

- Authenticated POST /api/v1/connections/square/authorize with bounded empty JSON
  object `{}` returns 200 `{ "authorization_url": "..." }`. Reject non-object,
  extra fields, malformed/trailing JSON; never accept tenant or redirect input.
- Public GET /oauth/square/callback accepts one state and code XOR provider error.
  Success redirects 302 to `/connections?provider=square&result=connected`.
  Any failure redirects to
  `/connections?provider=square&result=failed&code=authorization_failed`.
- Authenticated GET /api/v1/connections returns square, meta, tracking as described
  in section G. No additional Square HTTP endpoints.

Begin generates 32 random bytes as an opaque base64url state, stores SHA-256(state)
and verified tenant with a 15-minute expiry, and sends the raw state in the provider
URL and a browser cookie. Cookie: HttpOnly, SameSite=Lax, Path=/, no Domain, Max-Age
15 minutes. On HTTPS use Secure and __Host-square_oauth_state. Only allowed Sandbox
localhost HTTP uses non-Secure square_oauth_state. Latest attempt in a browser wins.

Callback validates unique bounded state/code/error values, compares cookie/state in
constant time, then atomically DELETEs the unexpired attempt RETURNING tenant_id.
Only a valid cookie binding can consume a row. Consume before exchange, including
provider denial. Clear a matching cookie after the callback, including failures;
mismatched callbacks neither consume another row nor clear a newer cookie. Cleanup
expired attempts hourly. Duplicate/concurrent callbacks cannot exchange twice.

Acquire the tenant lock before exchanging a code. Require a complete, usable token
response, then compare merchant_id with existing connection metadata regardless of
its status. Reject a different merchant before credential writes. A failed initial
exchange creates no connected row; failed reconnect preserves usable credentials,
tracking, checkpoints, payments, and merchant identity. No automatic code-exchange
retry when its outcome is uncertain. Set Cache-Control: no-store and Referrer-Policy:
no-referrer on OAuth responses; never forward secrets/raw provider errors.

Use only MERCHANT_PROFILE_READ, PAYMENTS_READ, CUSTOMERS_READ. Production authorization
host is connect.squareup.com; Sandbox authorization host is squareupsandbox.com;
both use /oauth2/authorize. Production sets session=false. API hosts are
connect.squareup.com and connect.squareupsandbox.com respectively. Registered redirect
URI is fixed in configuration and repeated in the exchange. Codes expire after five
minutes at Square; local attempt lifetime does not extend this.

The encrypted bundle contains access_token, refresh_token, obtained_at. Foundation
already owns token expiry and merchant ID. Refresh after six days or when expired,
using confidential-server refresh_token grant without scopes. Validate same merchant
and a complete response before saving. Retry reusable refresh grants only for bounded
transient failures. Preserve usable credentials on temporary failure. A documented
invalid/expired access-token response permits one refresh and one retry of the GET;
a rejected refreshed authorization or revoked/invalid grant marks needs_reauthorization.
Do not classify arbitrary 403s, application misconfiguration, network failure, or
expired-but-refreshable access alone as revoked seller authorization. A definitively
unusable grant stops worker calls until reconnect. Auth failures in optional name
fetches still obey this rule.

### D. Polling, location discovery, and recovery

Run immediately on startup and on a fixed hourly ticker through the foundation
supervisor. Process connected Square tenants sequentially for the pilot; isolate
per-tenant failures so the loop survives. Each tenant gets a five-minute budget.
A busy lock is not a failed sync. Reload metadata under lock and capture U before
provider work. Discover locations before listing payments, including inactive ones.

Ordinary shared lower bound L = successful checkpoint minus five minutes. Without
a checkpoint use connection.created_at minus five minutes (the ingestion baseline).
Authorization does not activate tracking. New location discovery widens L to the
baseline for ALL locations. Retain a union of current and previously observed IDs.

Before processing newly discovered IDs, atomically merge them into the retained set
and set square_sync_failed=true, leaving the successful checkpoint untouched. Any run
starting with that flag set also replays from baseline across all locations. This
conservative recovery uses the existing bit, costs a larger replay after failures,
and briefly exposes failed while new-location catch-up is incomplete. Only complete
success clears it. If a retained location becomes inaccessible, fail visibly instead
of pretending its window succeeded. No coverage table or per-location progress.

For each current/retained ID, call GET /v2/payments with exactly the same L/U, explicit
location_id, limit=100, sort_field=UPDATED_AT, sort_order=ASC,
updated_at_begin_time=L, updated_at_end_time=U, begin_time=1970-01-01T00:00:00Z,
and end_time=U. Broad creation bounds prevent the default one-year filter from losing
old-created payments that complete now. Follow every cursor even on empty/short pages;
only absent/empty cursor ends a location. Repeated cursors, malformed or contradictory
location/window responses, more than 1,000 total pages, or budget exhaustion fail the
cycle, never silently truncate it. If the clock makes U earlier than the retained
checkpoint, fail without regressing it.

Persist completed facts before contact retrieval, with pending intent where applicable,
so interruption leaves recoverable work. Short independent writes may survive a failed
cycle. Insert only observations that are canonically COMPLETED. New noncompleted
observations need no row. Older provider versions cannot overwrite facts/outcomes;
equal versions can recheck contacts but never rewrite completion or duplicate rows.
A newer noncompleted observation of a stored record preserves identity/completion and
becomes ignored/payment_not_completed. A live/recheck GetPayment may be newer than U;
apply it safely while the final shared checkpoint still advances only to U.

Snapshot pending/waiting IDs for hourly rechecks, including overdue records. Assess
those not already assessed during this pass, fetching current Payment first, then
Customer if linked. Continue available rechecks after nonfatal polling errors while
time remains; stop on cancellation, DB-session loss, or authorization loss. A lookup
failure leaves pending and makes the cycle fail. Only when ALL location pages and
required rechecks succeed does one short transaction set checkpoint=U,
last_synced_at=completion clock, and sync_failed=false. Failure preserves previous
checkpoint/last success and sets sync_failed=true. A crash may leave the old flag;
the old checkpoint and pending records still force safe replay/rechecks.

Best-effort GET /v2/merchants/me refreshes cached business_name; ordinary display-only
failure does not fail ingestion. Do not substitute a location's nickname.

### E. Completion, amount, and eligibility

Facts come from canonical Payment. Require identity, location, parseable updated_at,
amount_money.amount as int64, and amount_money.currency; never substitute total_money,
convert currencies, merge payment IDs, or ingest refunds. Reject missing required
facts visibly and keep the checkpoint rather than inventing values.

On first insertion choose card_details.card_payment_timeline.captured_at when present;
otherwise freeze first observed COMPLETED.updated_at. Never replace completed_at,
even when capture evidence arrives later. This is the explicitly approved estimate
for sources without capture evidence; it may be later than actual completion and
change activation inclusion, reporting dates, and the seven-day deadline. Do not use
created_at, poll time, or delivery time. Malformed timestamps fail processing.

| Condition, in precedence order | Eligibility / reason |
| --- | --- |
| Stored record is now canonically noncompleted | ignored / payment_not_completed |
| Tracking has no start | ignored / tracking_inactive |
| Completion before tracking start | ignored / before_tracking_start |
| In scope and current Customer has nonblank email or phone | eligible / null |
| Successfully missing link, before completion + seven days | waiting_customer / customer_not_linked |
| Successfully linked but no candidates, before deadline | waiting_customer / no_usable_customer_identifier |
| Same proven absence at or after deadline | unmatched / corresponding absence reason |
| Required Payment/Customer lookup failed | pending / customer_lookup_pending |

For pending insertion before first assessment, use pending/customer_lookup_pending.
Missing Customer (NOT_FOUND) is an unavailable profile, not a successful empty one;
keep pending and retry. An unresolved provider failure can remain pending beyond
seven days. Once proven absence becomes unmatched, stop its routine checks; later
canonical Payment updates can reconsider it. Customer-only changes after that cutoff
are not promised to trigger polling. Whitespace may be ignored for candidate presence;
Meta-specific validity, formatting, and hashing remain outside scope.

### F. Public server consumer and activation contract

Provide tenant-scoped methods on the Square service, callable without polling/client
knowledge. No public browser route for these operations:

| Method | Contract |
| --- | --- |
| ListPayments(ctx, tenant, page) | Durable facts with eligibility; ascending completed_at/payment ID keyset, default 50/max 100, optional eligibility filter, next cursor; no contacts or Square cursor/checkpoint |
| GetPayment(ctx, tenant, payment ID) | One durable fact record; cross-tenant and absent IDs behave identically |
| PreparePayment(ctx, tenant, payment ID) | Require existing durable record; under tenant lock fetch current Payment and Customer as needed, reclassify, return transient contacts only when currently eligible |
| ActivateTracking(ctx, tenant) | Require connected Square; under lock set start to server now once, return original timestamp on repeats; no backdating, no Meta prerequisite invented |
| PrepareTestPayment(ctx, tenant, payment ID) | Require tracking inactive and connected Square; fetch one explicitly named COMPLETED payment, persist minimal facts ignored/tracking_inactive with immutable completion, and return transient contacts for the test only |

Durable fact DTO: connection_id, square_payment_id, square_location_id, completed_at,
amount_minor, currency, eligibility, eligibility_reason. No duplicated tenant in rows;
the tenant is mandatory input to reads. A caller cursor is not authorization. Keep
contact storage private in server DTOs with explicit accessors; never make the DTO a
browser response, log attribute, provider-facing error, or durable queue payload.
Only email and phone candidates cross this server boundary. Raw provider objects do
not. PreparePayment returns typed not-ready/not-found/provider-unavailable errors;
ordinary ineligibility is a fact outcome. A provider observation older than local
facts returns retryable unavailability rather than stale contacts.

Controlled testing is the narrow named-payment exception to normal ingestion windows.
It never enables live eligibility, activates tracking, advances checkpoints, sends an
event, or adds a test-state column. Repeated test preparation reuses durable completion
so the approved fallback remains stable. Operational test orchestration belongs to
later pilot work; do not add a CLI or actual Meta integration here.

### G. Status, transport, configuration, and integration wiring

GET connections performs metadata-only reads, no credential decryption/provider calls.
Square status comes from foundation; never return selection_required for Square.
Details: merchant_name cache or null; last_synced_at or null; sync_status failed when
the bit is true, otherwise not_started without a success, current through two hours
since success, then stale. Preserve name/time while reauthorization is needed. Absent
Square row is disconnected/null/null/not_started. Tracking is inactive/null or
active/started_at from its separate start column. The response must also contain meta:
existing foundation status or disconnected, ad_account=null, dataset=null,
last_reported_at=null, reporting_status=not_started. This implements response shape,
not Meta selection/reporting functionality.

Configuration is four values: SQUARE_APPLICATION_ID, SQUARE_APPLICATION_SECRET,
SQUARE_ENVIRONMENT (sandbox/production), SQUARE_REDIRECT_URI. All absent leaves Square
disabled for existing foundation startup; any partial/invalid group fails startup.
Disabled authorize returns 503 service_unavailable; status remains locally readable,
and callback still safely fails instead of falling through to SPA content. Validate a
fixed absolute callback at /oauth/square/callback without query, fragment, or userinfo;
HTTPS is required except explicit localhost Sandbox development. Do not expose secrets
in errors. Derive hosts from environment; test the network via injected HTTP boundary,
not browser-controlled base URLs. Register exactly two authenticated routes and one
public callback. Keep public callback registration distinct from protected handlers;
a small optional public-routes argument/config is sufficient, not a router redesign.

Pin Square-Version 2026-09-16. Ten-second HTTP request timeout, 4 MiB maximum JSON body,
no following provider HTTP redirects. GETs/reusable refresh grants make at most three
attempts on transient network failure, 429, or 5xx; exponential jitter starts at 250 ms,
caps at two seconds. Respect longer Retry-After when within remaining operation budget;
otherwise return retryable failure without retrying early. Honor context cancellation
while waiting. Code exchange gets one attempt. Do not log error strings containing
request URLs, bodies, provider details, tokens, customer IDs, or contacts. Log safe
operation/category, counts, duration, request ID, and tenant/connection as needed.
Retain foundation JSON errors and safe fixed OAuth redirects.

## Step 1 — Complete the backend Square integration

**Outcome:** Square connection and payment processing work end to end through HTTP,
PostgreSQL, the background lifecycle, and the server consumer contract above.
**Depends on:** the approved foundation already in this checkout.

### Files

Create:

- db/migrations/000002_square.up.sql and db/migrations/000002_square.down.sql
- db/queries/square_oauth.sql, db/queries/square_connections.sql, db/queries/square_payments.sql
- internal/store/square.go, internal/store/square_session.go, internal/store/square_payments.go
- internal/square/client.go, internal/square/oauth.go, internal/square/payments.go,
  internal/square/customers.go, internal/square/errors.go, internal/square/client_test.go
- internal/service/square.go, internal/service/square_oauth.go,
  internal/service/square_payments.go, internal/service/connections.go
- internal/handler/square.go, internal/handler/connections.go
- internal/background/square.go
- internal/integration/square_test.go (shared test setup),
  internal/integration/square_oauth_test.go, internal/integration/square_sync_test.go,
  internal/integration/square_payments_test.go, internal/integration/square_migrations_test.go

Modify:

- sqlc.yaml: include both explicit up migration paths in schema order
- db/queries/provider_connections.sql and internal/store/provider_connections.go:
  scoped DBTX support, safe metadata/status operations, preserve Square columns
- internal/service/provider_credentials.go only for narrow credential lifecycle needs
- internal/store/models.go, internal/store/db.go, internal/store/provider_connections.sql.go,
  plus new generated square_oauth.sql.go, square_connections.sql.go, square_payments.sql.go
  through sqlc; regenerate existing identities.sql.go only if generator changes it
- internal/config/config.go and internal/config/config_test.go
- internal/httpapi/router.go, internal/httpapi/errors.go, internal/httpapi/router_test.go
- internal/app/app.go and internal/app/app_test.go
- .env.example and README.md for setup, permissions, callback hosts, operational boundaries,
  timestamp convention, and failure/recovery tradeoffs
- .gitignore, docs/mvp.md, docs/pipeline/square-integration/requirements.md, and this plan:
  include the existing task-owned planning edits and approved contract amendments

Do not modify web/src. No expected Go dependency, Docker, CI, or migration-runner
changes; existing net/http, pgx, vault, testcontainers, and migrate cover this scope.

### Changes (one commit; this order is an implementation sequence, not extra steps)

1. Add section A schema/queries, update sqlc schema inputs, generate adapters. Implement
   tenant session ownership from B and credential metadata/status extensions. Verify
   migration upgrade from populated 000001 and down/up in an isolated disposable DB.
2. Implement the narrow Square network client and error categories, OAuth exchanges,
   merchant/locations/Payments/Customers projections and transport policy C/G. Add
   network-boundary tests as those operations become available.
3. Implement OAuth service/handlers using real foundation credential sealing and
   session-bound saves. Add HTTP connection/reconnect/status tests, including
   cookie binding, consumed attempts, invalid grant, and merchant replacement rejection.
4. Implement durable payment facts, completion/eligibility E, the server methods F,
   and one shared-window synchronizer D. Add public-service recovery/isolation tests
   while each behavior is implemented; no mocked internal stores or clients.
5. Implement the startup/hourly loop and cleanup with external clock control in tests;
   wire the loop, handlers, metadata composition, and config into the existing app.
   Add route/lifecycle tests that observe real service/network behavior, not fake
   SquareService calls. Keep disabled foundation startup green.
6. Document actual integration/setup and the approved timestamp limitation. Confirm the
   frontend contract and scope fence, review the complete diff including generated and
   untracked files, and run the verification below.

### Invariants and failure behavior

Sections A–G are authoritative. In particular: never advance a partial checkpoint;
never write through a different session than the lock; never change merchant identity;
never overwrite immutable completion; never call provider failure proven absence;
never expose durable contacts or browser credentials. Do not fix an upstream
contradiction silently; complete unblocked work and report it under QUESTIONS.

### Tests and requirement traceability

Use real PostgreSQL with existing integration helpers or isolated disposable schemas/
databases when migration isolation requires it. Reuse real Clerk authentication with
local token/JWKS/directory boundaries. Use httptest for the Square server. Use a
controllable external clock for deadlines/ticks; no wall-clock hour/day sleeps.
Test doubles are permitted only for network, clock, filesystem, and third-party
boundaries. Do not mock internal services/stores, assert private methods, or inspect
DB state when HTTP/public service reads expose the behavior.

| Test file / requirements | Required observable cases |
| --- | --- |
| square_oauth_test.go; R1–R8, R35–R39, R42 | Successful browser initiate/callback and persisted status after service reconstruction; correct scopes/hosts/redirect; missing/expired/wrong-cookie/tampered/replayed/concurrent state; denial and uncertain exchange; malformed request; safe headers/cookie; failed initial versus failed reconnect; same-merchant reconnect preserves history/start; different merchant rejected; six-day refresh, one refresh after token rejection, transient preservation, revoked grant -> visible reauth; second tenant cannot consume/read another tenant's connection |
| square_sync_test.go; R4–R5, R11–R18, R40 | Multiple/inactive locations, new location baseline catch-up, discovery interrupted then disappearing location; explicit per-location queries, broad creation bounds, fixed L/U through all cursors, short/empty pages with cursor; old-created newly completed payment; page/location failure replay, restart after persisted partial facts, duplicate overlap; checkpoint advancement inferred from NEXT Square requests; repeated cursor/page limit/timeout fail visibly; temporary 429/5xx recovery; simultaneous sync and reconnect; session loss cannot allow stale writes; zero-payment and zero-location successful cycles |
| square_payments_test.go; R9–R10, R19–R34, R41, R43 | Inactive and pre-start outcomes; idempotent activation and exact start inclusion; controlled test remains excluded from live tracking; pending -> completed; separate deposit/balance IDs; amount_money versus total/tips; separate currencies; capture timestamp and noncard fallback remain immutable after later updates/restart; delayed linkage, empty profile, Customer-only changes during waiting, seven-day exact deadline, overdue restart, lookup outage/404 remains pending, later canonical update reconsiders unmatched; older canonical response never regresses facts or returns stale contacts; paged reads and current contacts on each PreparePayment; test completion stable across retries |
| square_oauth_test.go/square_payments_test.go; R35–R38, R42 | Cross-tenant payment get/list/prepare/test/activation; safe absent-ID behavior; capture HTTP responses and structured logs with recognizable fake secret/contact values through success and failure; contacts appear only through server preparation; attempts/credentials/payment facts survive reconstruction |
| square_migrations_test.go; R14–R17, R36–R38 | Populated foundation -> 000002 -> application reads preserve existing credential/tenant identity; new constraints reject invalid identities/outcomes; down/up in isolated DB preserves foundation; duplicate payment applications observed as one service result; direct DB inspection ONLY for explicit migration/schema or credential-at-rest acceptance |
| client_test.go and config/router/app tests; R2, R7, R18, R35, R39 | Actual Square request/response contracts, version header, timeout/body bounds, redirection rejection, retry/cancellation/Retry-After and no uncertain code replay; startup config all/none/partial; authenticated route protection/public callback; exact connections JSON/nulls/freshness; supervisor startup and hourly behavior through provider requests, cancellation and continued processing after a tenant failure |

Use distinct fixture identities with shared TEST_DATABASE_URL; avoid a migration down
against the common test database. To induce connection loss, the test may control the
PostgreSQL boundary (dedicated pool/session termination); assert recovery through
subsequent public reads and Square requests. Do not assert advisory-lock implementation
queries or raw checkpoint columns. Schema/at-rest inspection is limited to requirements
that cannot be observed via a public read path. No tests for private helper renames.

### Verification

During implementation run targeted new tests while developing. Before the single
commit, execute the repository checks and one race check for the concurrent backend:

```sh
make generate-check
make format-check
make lint
make railway-check
make typecheck
make test
make build VITE_CLERK_PUBLISHABLE_KEY=pk_test_mithril_verification
make docker-build VITE_CLERK_PUBLISHABLE_KEY=pk_test_mithril_verification
go test -race ./internal/integration/... ./internal/square/... ./internal/background/...
git diff --check
```

Use existing TEST_DATABASE_URL or testcontainers with Docker. Install declared npm
packages using npm ci / npm ci --prefix web only if missing; no dependency updates.
Frontend commands above are unchanged repository regression checks, not frontend
implementation or browser verification. No browser is required; if later visual
verification becomes necessary, the user's AGENTS requires Playwright MCP and forbids
personal-browser fallback. Do not skip sandbox-blocked checks; seek the permitted
execution route and report unresolved blockers with actual output under QUESTIONS.

After verification, immediately launch the required fresh read-only gpt-6-astra
implementation review, including full diff/untracked evidence and results. Fix accepted
findings; obtain explicit commit approval before committing. Before build record HEAD
as feature base and the one-step ledger. Carry the explicitly listed task-owned
planning edits into this commit; preserve unrelated user changes if any appear.

**Commit message:** `Implement backend Square connection and payment synchronization`

## Explicit assumptions, risks, and manual acceptance

- The approved five-minute overlap and first-COMPLETED estimate are application policy,
  not exact guarantees of Square visibility or completion. Larger recovery replay is
  accepted to avoid new durable location coverage state.
- The single-business pilot fits sequential five-minute tenant runs and 1,000 pages.
  Exceeding either limit is a visible failed cycle; never silently skip data.
- Customer-only changes after unmatched are not discovered without a later Payment
  update. Outages may remain pending beyond seven days. Current contacts require a
  live provider read at delivery preparation, as the user explicitly chose.
- Seller IDs and secret values are external prerequisites. Automated acceptance uses
  canonical Square network fixtures. Do not claim a real Square Sandbox account or
  Kevin's account was authorized unless that manual check is actually performed.
- Optional later Sandbox check: authorize a configured test seller, observe connection
  status, complete a controlled payment, run the real service/poller and verify stable
  facts/transient candidates through the server boundary, then reconstruct the service.
  No Meta delivery or live pilot activation is part of that check.
- Unresolved planning questions: none before cold review. Critic findings must be
  assessed against approved contracts; material design changes need to be surfaced.

## Official integration sources and upstream impact

Stage 6 researched official Square docs online on 2026-09-25. Key implementation
sources: [permissions](https://developer.squareup.com/docs/oauth-api/square-permissions),
[authorization URLs](https://developer.squareup.com/docs/oauth-api/create-urls-for-square-authorization),
[token exchange](https://developer.squareup.com/reference/square/o-auth/obtain-token),
[refresh guidance](https://developer.squareup.com/docs/oauth-api/best-practices),
[locations](https://developer.squareup.com/reference/square/locations/list-locations),
[ListPayments](https://developer.squareup.com/reference/square/payments-api/list-payments),
[card timeline](https://developer.squareup.com/reference/square/objects/CardPaymentTimeline),
[customer linkage](https://developer.squareup.com/docs/customers-api/use-the-api/integrate-with-other-services),
[customer retrieval](https://developer.squareup.com/docs/customers-api/use-the-api/retrieve-profiles),
and [errors](https://developer.squareup.com/docs/build-basics/general-considerations/handling-errors).

The user-approved completion estimate is already recorded in docs/mvp.md and R23–R24;
contact minimization is recorded in R36. The HTTP contract is unchanged. No new schema
beyond approved stage 5 was required by stage 6. .gitignore preserves only this final
implementation-plan.md from new pipeline artifacts; existing tracked requirements
stay tracked. Do not add ignored metaplan/data-models/high-level-design/research files
to the implementation commit.
