# Paid lead conversion and spend reporting

Status: approved by the user on 2026-10-06 after two cold reviews; implementation proceeds one reviewed and approved commit at a time.

## Goal and scope

Mithril answers two questions for one connected business: how many unique paid Facebook/Instagram Instant Form leads became **new** paying Square customers, and how much was spent on lead-form ads versus gross receipts from those matched new customers. It does not infer causal advertising lift or use Meta-attributed Purchase revenue.

Existing code provides encrypted credentials, Meta account selection/dataset/system-user setup, hourly Square ingestion, and `GET /api/v1/connections`. This feature reuses those connections and the Square payment table. It adds lead access, provider reporting reads, background matching, durable results, and an internal report service. There is no new HTTP route or UI. CAPI, Test Events, dashboard endpoints, pilot activation, refunds, currency conversion, and campaign management are excluded.

## Execution and architecture

```text
Existing Meta OAuth callback → acquire optional Page grants → retain inside encrypted credential
Existing selection/provisioning → assign business Pages to system user → save reporting Page IDs
Application startup/hourly timer → ReportingRefreshService.RefreshDue
  → tenant reporting lock and current scope
  → Meta ad inventory, paid leads, daily Insights spend (all pages)
  → Square initial history or changed payments, direct contact rechecks (all locations/pages)
  → read retained reporting inputs and overlay validated new observations
  → BuildDailyCohortResults: group people, match, exclude prior payers, total receipts
  → one transaction: facts + daily results + checkpoint
  → failure: safe attempt metadata only, previous results remain
Future dashboard backend → LeadReportService.Get
  → one database snapshot of saved daily results, daily spend, checkpoint
  → range totals, nullable rate, availability and freshness
GET /api/v1/connections → saved freshness metadata only
```

Concrete provider clients and stores follow the repository's existing constructor pattern; do not add interfaces only to mock internal collaborators. Provider network, clock, and database are system boundaries. Reads never load/decrypt identity evidence or rerun matching.

### Product rules

1. Only paid Instant Form submissions from the selected account enter the cohort; organic/test/unknown-source submissions cannot become paid leads. Spend includes lead-form ads with zero submissions.
2. Group repeated consistent submissions into one person, assigning their earliest **known** paid submission date. Group across all retained history before filtering dates. Match normalized email/phone; names indicate conflicts only. Conflicts remain unverified. Multiple consistent Square profiles may contribute distinct payments to one person; one payment cannot count twice.
3. Exclude identifiable pre-lead payers from denominator and numerator. Missing contacts, conflicting identity, and uncertain payment ordering produce unverified **submission** counts, not inferred people. No matched payments after fully checked history means a verified non-conversion.
4. Each person converts once. Sum every distinct completed gross `total_money` payment after their first lead through `as_of`, including deposit, balance, and repeat work. No conversion deadline. Later payments revise old cohorts. No refund subtraction.
5. Ad account IANA timezone defines lead and spend dates. Original instants determine payment order. Default range is the last three completed calendar months. Return a shorter contiguous fully checked range when that default cannot be covered; explicit ranges are never silently truncated. Missing versus legitimate zero must remain distinct; zero verified leads has null rate.
6. Money uses signed 64-bit integer minor units with overflow checks and explicit currency. Never use float for ingestion or money sums. Any matched different-currency payment suppresses the selected range's single revenue total, preserving conversions and spend.
7. A report describes conversions **so far** and receipts **through `as_of`**. Revenue is not filtered to the lead calendar period. Spend is filtered to that period.

### Matching and timing

Use deterministic normalized-contact indexes to avoid all-pairs comparisons. Trim email whitespace, validate a single address, case-fold for matching, and do not strip plus-tags or dots. Trim/collapse name whitespace and case-fold for conflict checks; never match by name alone. Strip phone presentation punctuation, require an explicit country code or an established single-country merchant context, and reject unsupported/ambiguous national formats instead of guessing. Start with the pilot's confirmed country rules; unsupported formats are unverified, not silently coerced.

Build connected groups from shared usable email/phone, then reject an entire connected group if it contains conflicting nonempty emails, phones, or names. Include customer evidence in conflict detection before assigning payments. Stable sorted provider IDs determine processing order, never which conflicting candidate wins. Every excluded paid submission gets exactly one reason: missing contact, identity conflict, or uncertain timing (in that precedence). Consistent Square duplicate profiles combine payment IDs.

Use `card_payment_timeline.captured_at` for exact card completion. For ordinary completed payments without exact capture, retain creation/update bounds; strict inequalities establish before/after, equality or straddling remains uncertain. Do not equate the existing `completed_at` fallback with exact timing. Persist `reporting_timing_basis` with each reporting payment observation: `card_capture` requires an exact capture, `created_updated` requires trustworthy ordinary completion bounds, and `unknown` is the conservative default for legacy/unproven evidence. Offline/external records whose timestamps do not establish a lower bound use `unknown` and remain timing-unverified on every later refresh, including after restart when those payments are absent from the incremental provider response; do not infer a new customer from server receipt time. Report results do not expose a fabricated exact payment date.

### Provider reads and authorization

Use existing Meta Graph version v25.0, request guards, bearer headers, appsecret proof, and safe error mapping. Add Page grant retrieval from the extended user token through `/{subject}/accounts`, requesting `id,access_token`. Use bootstrap Page grants to provision system-user Page access during `provisionDelivery`, then retain only the successfully provisioned reporting Page IDs in the system credential. Legacy credential blobs still decode but lack a verified reporting scope. Missing grants leave dataset/account setup usable and reporting unavailable with `lead_access_required`; they never turn an empty lead response into verified zero. Document required external login configuration and permissions (`ads_read`, `leads_retrieval`, `ads_management`, `pages_show_list`, `pages_read_engagement`, `pages_manage_ads`) and Leads Access Manager prerequisites. Do not change the external app configuration or authorize a live pilot.

Read ad inventory including inactive/archived ads and associated creative/Page/form references. Parse image/video/carousel form associations. Unknown creative shapes remain unknown rather than non-lead. Compare spend ad IDs and retained lead ad IDs against inventory; inaccessible/deleted/unclassified spend-bearing ads cannot silently disappear from spend coverage. Read leads for currently confirmed and previously known form ads; retain and flag form changes rather than discarding old leads. Lead fields: `id,ad_id,form_id,created_time,is_organic,field_data`; retain only email, phone, and name matching evidence. Missing source proof is incomplete coverage. Follow all pages, including an empty page with a successor where supported; repeated cursors, unsafe next URLs, conflicting duplicate IDs, malformed fields, and provider errors fail that attempted refresh.

Spend query: `/act_ID/insights`, `level=ad`, `time_increment=1`, `fields=ad_id,date_start,date_stop,spend,account_currency`, explicit inclusive `time_range`. No action attribution windows or action-report-time setting: these are spend-only reads. Convert decimals using the ISO currency exponent from existing dependency data, reject nonintegral minor-unit values and unknown currency. Successful complete replacement removes obsolete spend rows in the refreshed window, including prior nonzero rows now absent/zero; never add revisions to old values.

Refresh all still-retrievable Meta leads (up to 90 days) and last 90 full account-local spend dates each run. Exclude the partial earliest retention day and current partial day from complete coverage. Retain older facts. A retention gap cannot be bridged by pretending missed days were empty. User-approved amendment (2026-10-07): use current creative form associations to classify historical ad spend, with an explicit report note: “Historical reporting uses each ad’s current form settings. Past changes to those settings may affect the results.” Meta activity history documents change events but does not establish a reliable complete form-association reconstruction contract. Apply the assumption on each recent-period refresh; retain earlier saved daily classifications outside that window. Unknown/unsupported creatives, inaccessible spend-bearing ads, and incomplete provider pages still produce `source_incomplete`. A paid submission’s own ad/form IDs and explicit non-organic status establish its source even when its form differs from the current creative. Multiple forms on one ad never multiply spend; the daily spend form reference is one representative currently observed form. Full coverage means the requested provider reads completed under this disclosed classification assumption, not proof of historical settings. Do not claim populated live reconciliation passed.

Square reporting uses the existing Square credential-refresh/session path, not a copied token lifecycle. Initial history reads all locations (including retained inactive locations) with explicit created-at bounds beginning at `1970-01-01T00:00:00Z` through a fixed run upper bound; retain completed payments. Subsequent reads use updated-at bounds from the last reporting checkpoint minus five minutes, with explicit created bounds so Square's default one-year filter cannot exclude older modified payments. Newly discovered locations require full history. Reporting uses its own completion checkpoint and must not infer completeness from delivery eligibility or ordinary Square sync success. Existing `SquareService.SyncTenant` continues unchanged except additive provider DTO fields; it does not publish report results.

Every refresh directly retrieves each distinct customer ID linked to any retained or newly observed payment, once per ID. Do not rely on SearchCustomers: it can omit profiles whose public contact fields were cleared. Replace contact evidence on every associated payment, including clearing evidence after a successful empty-contact response. Retrieval failure, including unavailable/deleted profiles, fails the attempt with safe `source_incomplete`; preserve the prior report as stale instead of publishing old contact evidence as current. A lead with no remaining usable match is evaluated using the refreshed evidence and the approved verified-history rules. Credential refresh uses the existing shared Square lock; reporting lock is acquired first and released reliably. Snapshot reporting inputs after provider retrieval; report-owned fields, not mutable delivery fields, supply matching evidence.

### Publication, scope, and schedule

Use one reporting advisory lock per tenant. Scope comprises tenant, Meta connection/account/timezone/currency, and Square connection/merchant. Recheck selections and credential generations at commit; a scope change aborts publication. Token refresh generation changes performed by this same run must be accounted for. Failure metadata must be scoped too, so an old run cannot mark a newly selected account failed.

Gather/validate provider pages and calculate results before the publication transaction. Bound each attempt to 15 minutes, 10,000 provider pages and 100,000 retained matching records; exceeding a limit reports `source_incomplete` and leaves prior results. These are pilot safety limits, not silent truncation. Keep counts of progress safe; never log contacts, credential blobs, access-token URLs, or raw provider payload/error text.

Run due checks at startup and hourly. Success becomes due after 24 hours; failed attempts retry at the next hourly check. A failure on one tenant must not stop others. Process cancellation stops further provider calls and leaves no partial publication. No external scheduler/config dependency is needed.

Freshness: `not_started` before an attempt; `failed` after failure with no usable complete report; `stale` when prior complete results exist and the latest attempt failed or last success is older than 36 hours; otherwise `current`. Read these states against the clock at request time. Account/scope mismatch is unavailable rather than exposing old account results. Credential loss for the same scope keeps previous results stale.

## Storage contract

Add one reporting migration after inspecting current main and neighboring migration files. Do not assume the old tentative reservation of 000008 remains valid; choose the next reconciled version and use the exact same version in sqlc schema configuration. Do not create a missing-version dependency on another branch. The migration and consumer code are one commit.

- `meta_lead_submissions`: PK `(connection_id,ad_account_id,lead_id)`; form/ad refs, submitted_at, source_status, sealed minimal contact (ciphertext/nonce/key version all-or-none), observed_at. Date index. Upsert by provider identity.
- Existing `square_payments`: add reporting merchant/customer IDs, gross amount, currency, created/captured/provider-updated timestamps, provider status, reporting_timing_basis (`card_capture`, `created_updated`, `unknown`), sealed normalized contact evidence and checked_at. Nullable for legacy rows until reporting rechecks. Reporting-owned currency/update/status fields are required so ordinary delivery sync cannot change the meaning of an old saved reporting input. Preserve existing amount/completion/eligibility semantics on conflict. New historical rows use `reporting_only` with null reason; expand the existing check constraint. Existing delivery candidate filters must continue excluding it. No separate payment copy.
- `meta_lead_form_daily_spend`: PK `(connection_id,ad_account_id,ad_id,report_date)`; form reference, nonnegative minor amount, ISO currency, observed_at. Range replacement is atomic. Store spend from currently classified form ads; missing inventory/source proof belongs in coverage metadata, not a fabricated zero row.
- `meta_lead_cohort_daily_results`: PK `(connection_id,ad_account_id,square_connection_id,square_merchant_id,cohort_date)`; nonnegative verified/converted counts, converted <= verified, unverified primary-reason counts, nullable nonnegative gross revenue, currency and nullable mixed-currency reason. Replace the entire active-scope result set, including deleting obsolete rows after regrouping. No persistent person/match graph.
- Existing Meta connection: typed JSON checkpoint with version, full scope, fully checked contiguous lead/spend bounds, earliest Square history time, known locations, payment updated-at bounds, payment `as_of`; last_complete_at, last_attempt_at, safe failure reason and failure scope. Empty complete periods are represented by checkpoint coverage even when no result rows exist.

Contact encryption reuses tenant-bound Vault with distinct Meta-lead/Square-contact purpose contexts and record identity in authenticated context. No raw contacts or contact indexes in SQL. Save facts, results, and complete checkpoint in one transaction. Query report results/spend/checkpoint in one read-only repeatable-read transaction. DB rollback leaves all prior published numbers intact. Ordinary Square writes cannot change saved daily results. Reconnection keeps same-scope historical facts; different account/currency/timezone/merchant never inherits coverage.

## Public interfaces

`ReportingRefreshService.RefreshTenant(ctx, tenantID) error` runs an explicit refresh; `RefreshDue(ctx) error` is the scheduler entry. Errors are typed safe service/provider errors; record failure metadata when the DB remains usable.

`LeadReportService.Get(ctx, tenantID, LeadReportQuery{StartDate, EndDate}) (LeadReport,error)` is the dashboard backend interface. Dates are optional together, strict `YYYY-MM-DD`, inclusive, and ordered. One missing date, malformed/reversed dates returns a typed validation error. A syntactically valid uncovered/future range returns unavailable data. Return the historical-settings note in `Notes` for saved reports, requested/actual dates, timezone, verified coverage start, payment as_of, last complete time, verified count, converted count, nullable conversion rate (0–1), unverified submission count/reasons, spend and gross revenue money values. Each metric group has current/stale/unavailable and safe reason. Unknown values are nullable; verified zero is not null. Report unavailable on incomplete explicit coverage; default uses latest contiguous fully covered subrange within the requested three months, or unavailable if none exists. DB failure returns service unavailable, not fake empty data.

Only changed HTTP contract: add nullable `meta.reporting_reason` to `GET /api/v1/connections` and fill existing `last_reported_at` and `reporting_status` using the rules above. Existing auth, provider setup states, and 401/503 error envelopes remain. No provider call from either report read or connections read. Safe reasons include `lead_access_required`, `connection_unavailable`, `source_incomplete`, `refresh_failed`, `refresh_overdue`, `mixed_currency`.

## Ordered commits

### 1. Add provider reads and preserve lead-access credentials

**Outcome:** Existing authorization can retain Page grants, and concrete provider clients expose reporting reads with tested pagination/error handling. No background reporting is activated yet.

**Depends on:** None.

**Files:** create `internal/meta/reporting.go`, `internal/meta/reporting_test.go`, `internal/square/reporting.go`, `internal/square/reporting_test.go`, `internal/service/square_reporting.go`, `internal/integration/meta_reporting_authorization_test.go`, `internal/integration/square_reporting_test.go`; modify `internal/meta/assets.go` only to reuse existing pagination if necessary, `internal/square/payments.go`, `internal/square/customers.go`, `internal/service/meta_connection.go`, `internal/integration/meta_connection_helpers_test.go`, `docs/validation.md`; include this plan.

**Changes:**
1. Implement provider methods/DTOs and validations described above. Reuse request transport and safe error handling. New Square DTO fields must not impose reporting validation on existing delivery-only responses.
2. Add Page-token retrieval and backward-compatible encrypted credential fields. Attempt grants during callback; missing reporting permission does not destroy the existing connection. Preserve grants when promoting to system-user credentials; reconnect replaces grants from the new authorization, never combines different users' grants blindly.
3. Add a concrete Square reporting collection method using existing `SquareService.access` inside its session lock. It returns a bounded in-memory observation batch to the reporting caller without saving reporting facts or changing delivery statuses. Parameters include fixed bounds, retained customer IDs and known locations. The caller owns its reporting checkpoint.
4. Document required external permissions, missing-access behavior, and read-only live validation steps. No live mutations or lockfile changes.

**Invariants/failures:** No credential leakage; all pages or an error; old credential blobs work; setup still works without lead grants; reporting access does not depend on CAPI acceptance. Follow the provider and timing rules above.

**Tests:** public provider clients with HTTP test servers; public OAuth/service boundaries with real DB for preservation/reconnect/restart/legacy credentials. Verify multiple and empty intermediary pages, unsafe/repeated cursors, missing permissions, malformed responses, inactive/zero-lead ads, currency decimals, explicit history bounds, all locations, direct contact rechecks after field removal, total_money versus amount_money, and capture/unknown timing DTOs. Provider failure yields no success batch. Existing Square and Meta tests remain green.

**Verification:** `go test ./internal/meta ./internal/square`; `go test ./internal/integration -run 'TestMeta|TestSquare|TestConnections' -count=1`; `make verify`.

**Commit message:** `Add provider reads and credentials for lead reporting`

### 2. Publish durable matched-lead reporting and freshness

**Outcome:** Daily refreshes publish both answers; future dashboard callers read saved results; the existing connections endpoint reports real freshness.

**Depends on:** Step 1.

**Boundary benefit:** Provider auth/transport work has an independently tested commit. This second commit keeps the schema, matching, atomic publication, scheduler, and read contract together so no deployed intermediate state claims reporting without working storage.

**Files:** create `db/migrations/<reconciled_version>_meta_reporting.up.sql` and `.down.sql`, `db/queries/meta_reporting.sql`, `internal/store/meta_reporting.go`, `internal/store/meta_reporting_session.go`, generated `internal/store/meta_reporting.sql.go`, `internal/service/meta_reporting.go`, `internal/service/lead_report.go`, `internal/service/lead_matching.go`, `internal/background/meta_reporting.go`, `internal/integration/meta_reporting_test.go`, `internal/integration/meta_reporting_matching_test.go`, `internal/integration/meta_reporting_failures_test.go`, `internal/integration/meta_reporting_migrations_test.go`; modify `sqlc.yaml`, generated `internal/store/models.go` and affected query outputs, `db/queries/meta_connections.sql`, `internal/store/meta_connections.go`, `internal/service/connections.go`, `internal/app/app.go`, `internal/integration/connections_test.go`, `docs/mvp.md`, `docs/projects.md`, `docs/api.md`, `docs/validation.md`. Keep router/config/lockfiles unchanged unless a demonstrated requirement forces an explicit plan amendment.

**Changes:**
1. Recheck migration numbering/shared-file coordination and add the storage contract plus generated queries. Down migration must remove reporting-only rows before restoring the old eligibility check, without deleting existing non-reporting payment rows; report data loss is expected for an explicit rollback.
2. Implement tenant lock, coherent matching-input load, reporting-only upserts, scope/generation fencing, atomic replacement and failed-attempt recording. Load saved inputs using tenant+account+merchant identifiers; merge new observations separately in memory.
3. Implement deterministic normalization/grouping/matching and daily results. Recompute all retained cohorts each successful refresh; remove obsolete totals. Overflow or invalid evidence aborts publication. Treat missing identifiers as unverified instead of guessing.
4. Implement initial/incremental orchestration, bounded pagination/cancellation, recent Meta rereads, complete contact rechecks, fixed Square as_of, all-source validation, and atomic complete commit. Failure preserves prior published report. Every money/count answer must be traceable to a completed scoped refresh.
5. Implement the read interface and connections freshness, then register startup/hourly scheduling via existing Supervisor. Read paths aggregate only saved results.
6. Rewrite long-lived product/project/API docs to the two-question scope. Remove obsolete dashboard/CAPI reporting promises from the active contract, identify existing delivery work as deferred, and document this internal interface without inventing dashboard endpoints. Preserve existing connection routes/setup descriptions. Document live comparison still outstanding.

**Invariants/failures:** Follow all product, scope, publication, freshness and read rules above. Imported history never activates tracking. Generated files must match migration/query inputs. Do not touch another worktree or message the concurrent agent without explicit user authorization.

**Tests and verification:** implement the acceptance matrix below with this commit, run `go test ./internal/integration -run 'TestMetaReporting|TestLeadReport|TestConnections|TestSquare' -count=1`, `go test -race ./internal/integration -run 'TestMetaReporting|TestLeadReport' -count=1`, and `make verify`.

**Commit message:** `Publish durable lead conversion and spend reports`

## Acceptance matrix

Exercise public refresh/report/connection/Square services and HTTP endpoints using real PostgreSQL and provider HTTP servers. Arrange tenants and credentials through existing public setup flows; do not mock stores, matching functions, or other internal collaborators, and do not query DB state as a reporting assertion. DB/network faults may be injected at those system boundaries, but inspect outcomes through public reads. Add tests with the behavior they protect, not afterward as private-helper mirrors.

| Observable requirement | Scenario and expected result |
| --- | --- |
| Revised observations are replacement | Replay provider pages/refresh; revise spend and payment value; one person/payment/ad-day contributes once. A disappearing spend row becomes zero only after complete replacement. |
| Conversions mature | Lead in September, deposit October, balance November: September remains one lead/converted person and receives both payments, even when September lies outside the Meta reread window. |
| Prior customers | Prior payment excludes person from numerator/denominator/revenue; customer profile creation alone does not. |
| Identity | Duplicate forms, matching phone/email, multiple consistent Square profiles, conflicting shared phones/names, missing contacts, transitive conflict chains, corrected customer contact and regrouped earliest cohort; cleared contact fields omitted from customer search still get directly rechecked, and a failed/deleted customer lookup preserves stale results. No double payment allocation. |
| Replaced matches | New evidence invalidates an old match: next refresh removes obsolete conversion/revenue and updates unverified submissions; no old row survives in a later cohort. |
| Paid forms and spend | Organic/test excluded; unknown source cannot establish complete coverage; form ad with no leads still adds spend; other ad spend excluded; inactive/historically changed/missing-inventory ads do not silently disappear. |
| Money | Gross includes tips; mixed currency preserves conversion count/spend but nulls revenue; zero-/three-decimal currencies and overflow are handled. |
| Time | UTC/local midnight, DST spring/fall, month/year boundaries, partial retention day, capture before/after/equal lead, uncertain completion interval, offline timestamp uncertainty that persists through restart and a second refresh without that payment in the incremental response; exact original instants decide order. |
| Coverage | Complete empty response returns zeros/null rate; no successful refresh returns unavailable; partial first backfill never claims full three months; explicit gaps unavailable; default shortened dates visible. |
| Failure preservation | Fail any later provider page, contact retrieval/decryption, timeout, or DB publication after an earlier successful run: previous counts/revenue/spend/as_of unchanged, status stale. Failure on first run: failed/unavailable. |
| Durable atomic publication | Restart services over same DB; report survives. Read while a refresh is blocked returns coherent old results; successful commit switches all values together. Ordinary Square sync cannot mutate published totals. |
| Freshness/scheduling | Fresh, >36h old, failed-after-success, failed-first, not_started; startup refresh, <24h not due, next daily due, failure retries, one tenant failure does not starve others. Use injected clock and public entry points. |
| Credentials and scope | Missing Page grants, revoked Meta/Square access, token refresh, malformed ciphertext; same-scope stale data retained; account/merchant/timezone/currency switch unavailable until backfill; reconnect during refresh fences old writes. |
| Tenant isolation | Identical provider IDs/contact values in two tenants cannot cross-match or appear in the other report; callers cannot select another tenant through HTTP params. |
| Fast reads | Disable provider HTTP servers and remove access to identity decryption after a successful refresh: saved report/connection reads still work; no matching/decryption dependency. |
| Delivery isolation | Backfilled payments do not activate tracking or become delivery candidates; ordinary existing eligible payment status survives reporting updates, observable through Square public interfaces. |

## Verification and workflow

Before implementation, record HEAD, inspect clean worktree, fetch origin/main and compare changes since the initial 699891ed checkout; incorporate needed upstream work explicitly, without resetting user changes. Inspect concurrent migration/shared-file changes read-only and reconcile versions. The root AGENTS.md file is absent in this checkout; the user's supplied working agreement governs this task.

Tests require Docker for the existing testcontainers PostgreSQL harness. Use its isolated databases, never a live customer DB. Run `make verify` with existing dependencies; if permissions prevent Docker/network/tool access, request the appropriate sandbox escalation and report unresolved failures, never skip silently. No frontend changes are planned; if that changes, Playwright MCP is mandatory.

Plan-build requires cold plan review before plan approval. Each implementation commit requires verification, readability review, cold implementation review, fixes, explicit user commit approval, then commit. Because two commits are proposed, run a cold whole-feature integration review after the second. Intermediate planning artifacts remain ignored; only this self-contained plan is tracked.

## Provider evidence and remaining validation

Official references checked during design:
- Meta [retrieving leads](https://developers.facebook.com/documentation/ads-commerce/marketing-api/guides/lead-ads/retrieving), [lead-ad creative fields](https://developers.facebook.com/documentation/ads-commerce/marketing-api/guides/lead-ads/create), [Insights](https://developers.facebook.com/documentation/ads-commerce/marketing-api/insights), [Insights parameters](https://developers.facebook.com/documentation/ads-commerce/marketing-api/reference/ad-account/insights), [long-lived Page tokens](https://developers.facebook.com/documentation/facebook-login/guides/access-tokens/get-long-lived), and [lead expiration](https://www.facebook.com/business/help/1526849577619206).
- Square [List Payments](https://developer.squareup.com/reference/square/payments-api/list-payments), [Payment](https://developer.squareup.com/reference/square/objects/Payment), [capture timeline](https://developer.squareup.com/reference/square/objects/CardPaymentTimeline), [changed customers](https://developer.squareup.com/reference/square/customers-api/SearchCustomers), [offline timestamps](https://developer.squareup.com/reference/square/objects/OfflinePaymentDetails).

Available live Meta test account has no lead-generating ads. Empty responses do not validate paid lead retrieval, historical creative coverage, or real matching accuracy. Remaining live comparison: same-account/date/form-ad spend against Ads Manager, paid submission IDs against Meta lead downloads, sample prior/new customers and gross receipts against Square, Page permission acceptance and timezone/currency. Obtain populated read access before claiming this comparison passed. No real events, ad mutations, or pilot activation are authorized.

## Upstream impact

Background matching and one saved daily result table are explicitly user-approved. The flow now names incremental Square payment reads and separates input retrieval from overlay/matching. Implementation detail adds reporting-owned payment update/status/currency evidence so the concurrent ordinary sync cannot corrupt matching inputs; preserve these fields independently of delivery state. Historical creative classification uses the explicitly disclosed current-settings assumption approved on 2026-10-07. Offline timing remains conservative. No new product outcome or endpoint is introduced.

Cold review pass 1 corrections: replace changed-customer search with complete direct contact rechecks and persist timing validity. These changes implement already-approved corrected-evidence and uncertain-timing behavior. A fresh second cold review reported no further concrete findings.

## Authorized manual test-mode amendment — 2026-10-07

The user requested a single `.env` flag, superseding the initial CLI proposal. Add `REPORTING_TEST_MODE=false` by default and enable it only in this reporting worktree's ignored `.env.local`. Require development, configured Meta, and Square sandbox; refuse production before provider reads. With the flag enabled, application startup registers a test-reporting loop instead of normal reporting; run immediately and once per minute. Discover forms on explicitly granted Pages and read only `GET /FORM/test_leads` after verifying form ownership. Include today's submissions and reuse normal matching/timing/prior-payer/gross-receipt logic in memory. Follow all pages, cap records/pages/time, fence scope/credential changes, and expose safe errors only. Log aggregate results marked `mode: test`, with counts/rate/revenue/as-of/unverified reasons. Spend is unavailable (`test_mode`), never simulated zero. No contacts or tokens in output. Do not persist test facts, results, checkpoints, delivery state or reporting freshness; ordinary Square OAuth maintenance may renew credentials. No CLI, dashboard endpoint/UI, schema change or additional environment selectors. Normal matching remains unchanged when the flag is false. Test provider pagination/source validation, configuration guards, same-day matching/replays, failures, production refusal, reconnect/tenant isolation and unchanged normal reports. Verify targeted/race/full suites and restore the local frontend build after `make verify`. Review this new amendment before seeking approval of the complete step-2 commit.


### Corrected automatic system-user reporting — 2026-10-08

The user explicitly requires one USER login followed by automatic system-user provisioning using that grant. Remove the mistakenly added separate system-login configuration, callback branch, store method, and tests. Keep the connected-account Reconnect Meta button as ordinary user reauthorization. Keep existing account/dataset/OBO setup and UTC response correction.

Use the existing partner admin system token to mint the client system token through the OBO relationship established with the user token. Request ad/business and lead/Page scopes when the partner token has the necessary permissions; verify the returned scopes. If reporting permissions are unavailable/denied, preserve ad/dataset setup using the existing base scopes and leave reporting unavailable. Assign only Pages in both the user's authorized Page list and the selected business's owned/shared Page inventory. Read all pages before assignment, merge existing Page tasks without removing them, and grant ADVERTISE, ANALYZE, MANAGE_LEADS (matching existing PROFILE_PLUS tasks when applicable). Use the bootstrap user's Page grant for assignment inspection and user token for the documented assignment request. Verify system-derived Page grants before recording the complete list of reporting_page_ids inside the encrypted system credential; discard bootstrap personal Page tokens after promotion. Any incomplete Page provisioning records no usable reporting Page scope. No new database migration.

Workers require a provisioned Page scope, inspect current system permissions, rederive Page credentials from that system user and restrict reads to the complete saved scope. Missing any expected Page fails the whole refresh, retains prior results and never falls back to personal Page tokens. OBO retries must not duplicate assignments or erase prior tasks. Test business/tenant isolation, missing permissions, pagination/partial failures, lost Pages, reconnect replacement, credential protection, system-only worker reads, and original user-login configuration on every authorization.

Correct the user-token extension request to Meta's documented GET oauth/access_token with grant_type=fb_exchange_token. Re-inspect the returned token/identity and preserve existing expiry checks. Verification uses provider boundary fixtures and public integration interfaces, full make verify, affected race tests, cold review, and local frontend restoration. Test accounts only; no CAPI or pilot activation.

Official [OBO guide](https://developers.facebook.com/docs/marketing-api/business-manager/guides/on-behalf-of/) documents client token scope minting using the partner system token, Page assignment using user authorization, and deriving Page tokens from the client system user. The partner token must itself have every requested permission. [Page assignments](https://developers.facebook.com/docs/graph-api/reference/page/assigned_users/) lists Page tasks and Page-token/pages_manage_metadata requirements for inspection. [Long-lived user tokens](https://developers.facebook.com/documentation/facebook-login/guides/access-tokens/get-long-lived) documents the GET extension request. Actual configured partner token was inspected read-only: it currently lacks the Page/lead scopes. Live completion therefore requires that credential's permissions to be updated; do not claim provider acceptance from fixture tests.


### Connections timestamp correction — 2026-10-08

Observed Connections UI rejected a valid 200 response because database timestamps serialized with the local -06:00 offset while the API contract/frontend require UTC. Normalize shared nullable database timestamp conversion to UTC, preserving instants and nullability. Verify Square last_synced_at and Meta last_reported_at through ConnectionsService with a non-UTC PostgreSQL scan location, plus the isolated browser with the actual safe local connections response. No response-schema relaxation or provider credential changes.


### User-token extension lifetime correction — 2026-10-09

Live reconnect returned an access token with omitted/zero expires_in and was rejected before inspection. Accept omitted, null or zero relative lifetime in the extension response, consistent with code exchange; retain rejection of empty tokens and invalid lifetime values. Complete must still inspect the returned token, verify app, USER type, same subject, required permissions and expiry before saving. Use inspection expiry when extension supplies none. Failed reconnect must preserve the previous connection. Cover these cases through the public OAuth HTTP flow. No provider response bodies or token values logged.

### Repeatable single-login onboarding — 2026-10-09

User-approved goal: one user authorization grants setup access, creates/reuses the dataset, obtains the client system token, assigns required assets, and hands off all background Meta work to that system token. No second system-login flow or manual Page assignment is part of normal onboarding.

Replace bootstrap Page `/assigned_users` inspection (requires `pages_manage_metadata`) with the system user's `/assigned_pages?fields=id,tasks`. Read the complete assignment inventory before mutations; preserve existing tasks when assigning only authorized Pages in the selected business. Use the bootstrap USER token only to perform the documented Page assignment. Give the system user ADVERTISE and ANALYZE on the ad account, preserving existing tasks, since lead retrieval requires advertising access. Verify system-derived Page grants, enumerate forms, and probe each existing form's leads with `fields=id&limit=1` before promotion. Empty form inventory verifies form access but cannot establish access to a future form; workers must continue handling revocation/customized Leads Access Manager failures.

A Page, lead permission, or provider failure must leave onboarding incomplete and retain the encrypted bootstrap grant for retry through the existing selection endpoint; do not promote a partially usable system credential. Retry missing bootstrap Page discovery using the same USER grant. Preserve the saved dataset so retries do not create another. Successful promotion discards all personal tokens. No new endpoint, schema, login configuration, or requested user permission. Existing connections created by the old partial-promotion behavior need one reconnect to repair their missing setup grant.

Verified official sources in the signed-in test browser: [OBO steps 1–6](https://developers.facebook.com/docs/business-management-apis/business-manager/guides/on-behalf-of), [system-user assigned Pages and tasks](https://developers.facebook.com/documentation/ads-commerce/marketing-api/reference/system-user/assigned_pages), and [lead retrieval permissions](https://developers.facebook.com/documentation/ads-commerce/marketing-api/guides/lead-ads/retrieving). The read-only assigned-pages request succeeded with the actual client system token. Initial live corrected onboarding reused the dataset and assigned Page 1396417276882007 automatically; persisted SYSTEM_USER with only that Page ID, followed by a successful test worker read. This does not yet verify populated leads or payment matching.

Regression checks: one OAuth exchange/extension followed by setup failure, restart, same-grant retry, successful promotion, repeated selection without login or dataset duplication; assignment inventory failure; Page/lead access denied; missing system scopes; task preservation; selected-business Page isolation; system-only verification reads. Run targeted and race suites plus full `make verify`, restore the real local frontend build, and obtain a cold review before the step-2 commit checkpoint.
