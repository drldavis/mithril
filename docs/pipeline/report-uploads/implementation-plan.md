# Implement uploaded Meta reports with automatic Square matching

## Goal and scope

Answer exactly: how many uploaded paid Instant Form lead people became new paying
Square customers, and how much was spent on Instant Form ads versus gross revenue
from those matched customers. Replace the default automatic Meta reporting dependency
with lead/spend CSV uploads and a simple tutorial. Square remains automatic.

No Meta login, approval, dataset or token is required for uploaded reporting. No CAPI,
pilot activation, refunds, FX conversion, account-switch UI, manual matching, generic
spreadsheet mapping, campaign changes or new dashboard metrics. Preserve credentials,
legacy facts and payment delivery eligibility. USD only, with no currency question.

## Existing versus proposed behavior

Existing `ReportingRefreshService` requires a Meta connection and combines Meta/Square
collection before publication. Existing `buildDailyCohortResults`, encrypted Square
history and conservative identity/payment timing rules are reusable. Frontend calls
`/api/v1/dashboard`, but that backend route does not exist. Existing overview schemas
are obsolete for this feature. Proposed implementation adds durable import acceptance,
Square-only background matching, read APIs, and the Data/upload/two-answer UI.

```
Data -> bounded preview -> review -> durable accepted batch -> import worker
  -> atomic lead/spend facts + source revision
  -> Square-only refresh -> retained inputs + validated Square changes
  -> existing matching -> atomic saved cohorts + published coverage/as-of
Overview -> saved report read (no provider calls or matching)
```

Import success and matching success are separate publication boundaries. A published
report header snapshots the source revision, lead coverage and Square merchant/as-of.
New imports must not relabel old totals as recalculated. Spend is independently readable.

## Reporting rules

- Group consistent normalized email/phone submissions into people. Names alone do not
  match. Conflicting evidence and missing contacts remain unverified submissions.
  Combine consistent Square profiles; exclude identifiable customers who paid before
  their earliest retained paid lead. Preserve uncertain completion ordering as unverified.
- Conversion counts each new paying person once; sum distinct later completed gross
  Square payments, including deposits, balances, tax/tips and repeat receipts, without
  a conversion deadline. No duplicate totals on repeated imports or later refreshes.
- Lead cohort date is the lead instant in the saved ad-account IANA timezone. Square
  exact capture or conservative completion bounds determine before/after matching;
  payment dates do not restrict revenue to the lead-date range. Later payments update
  older saved cohorts. Do not assume account timezone from a lead's UTC offset.
- Default last three completed calendar months, use latest contiguous published lead
  coverage within it and label the shorter actual range. Explicit incomplete ranges
  return unavailable relevant metrics; preserve gaps. Spend uses the same actual
  comparison interval. No uploaded leads means no default comparison interval.
- Rates are summed converted / summed verified, null for zero denominator. Non-USD
  matched payments make revenue unavailable, not conversions. Money uses checked
  integer minor units; reject malformed, negative or overflowing spend.
- Label Results for uploaded leads and conversions so far. Uploaded periods never
  certify whole-account completeness. Unknown history beyond available Square evidence
  cannot prove lifetime absence of earlier payments; preserve existing explanatory note.

## Verified export boundary and carried verification

On 2026-10-10 downloaded original test exports with Playwright. Lead evidence:
`/tmp/flywheel-synthetic-leads-export.csv`: UTF-16 BOM, tab delimiter, id/created_time/
ad_id/form_id/is_organic/email/full_name plus Meta name/source columns. IDs l:digits,
f:digits; timestamps include offsets. Both known test leads export organic=true and
blank ad_id; no explicit test flag. No account ID, date range or account timezone.
Spend evidence `/tmp/flywheel-test-spend-custom.csv`: UTF-8 comma CSV, Reporting starts,
Reporting ends, Amount spent (USD), Account ID, Ad ID, plus unrelated metrics. Empty
account emits a summary row with blank dates and IDs 0; reject it as unsupported empty
spend, never verified zero. Conversion location selected in UI is absent from this CSV.

Support these original English exports, UTF-8/BOM or BOM-marked UTF-16, comma/tab as
appropriate; do not support arbitrary locale aliases or edited workbooks. Ignore
unneeded columns without retaining them. Require lead identity/time/form/source columns;
email and phone_number are optional recognized contact columns, full_name optional.
Normalize only numeric IDs and documented/verified type-specific prefixes (l:/f: in
fixture; documented lead/ad/adset/campaign prefixes must be covered by cited examples,
never arbitrary stripping). Keep IDs strings, reject exponent notation/zero IDs.
Paid lead requires explicit is_organic=false plus valid ad and form IDs. True is excluded;
missing/invalid source remains excluded unknown_source, not a paid lead. Do not invent
a test flag or use names as a test detector. The downloaded test rows are excluded by
organic/missing-ad evidence. Universal paid test-lead identification is not established.

Spend requires Account ID, Ad ID, Reporting starts, Reporting ends, Amount spent (USD).
Require same-day start/end on each usable data row. Reject aggregate multi-day exports,
conflicting same-key amounts, mixed account IDs, other currency headings and ambiguous
summary rows. A single recognized summary row with no valid ad/date is ignored only
when valid daily detail exists; it must not certify extra coverage. Header-only and
empty-summary-only files fail with a useful export instruction. Explicit ad/day zero is
valid and can replace prior spend; absence cannot overwrite prior keys with zero.
Ask for the actual selected export period (not min/max detail dates) and account timezone
once when missing. Reject records outside that declared period. Dates on spend rows
are already account-local dates. Do not infer USD from an unlabeled amount column.

Tutorial verified navigation: Business Suite -> Instant forms -> relevant form ->
Download -> Download by date range -> choose period -> Download -> CSV. Repeat for
forms; Meta's dialog says leads are downloadable for 90 days. Ads Manager -> correct
account -> Ads -> All ads -> search/filter -> Conversion location is Instant forms ->
Apply; choose same date range; Breakdown Day; Columns -> Customize columns -> Ad
settings -> Account ID and Ad ID, retain Amount spent; Save a copy applies columns;
Export dropdown -> Customize export -> CSV; check Include summary totals and
Include deleted ads that contain delivery data. Do not filter Results > 0 or active ads only. Include all intended forms/
Instant Form ads. Explain this scope during review; CSV alone cannot prove the filter.

Remaining release verification: populated paid lead export, populated daily spend
(including zero-lead ads), omission of zero-spend dates, and nonzero Ads Manager total
comparison. No ads exist in the authorized test account. Synthetic fixtures exercise
parser/aggregation behavior but do not close these live checks. No permission to publish
ads or inspect a real customer's data is implied. Unsupported source shapes fail closed;
do not claim automatic test detection. User-approved working assumption: a valid
complete export covers the inclusive dates confirmed during review even if some dates
have no detail rows. Within that supplied coverage, absent daily detail contributes
zero additional spend; outside coverage spend remains unavailable. Do not require a
row every calendar day. This is a product assumption awaiting live comparison, not
verified provider behavior and not an implementation/release blocker. Preserve existing
explicit-key correction semantics: omission in a later file never erases a previously
imported ad/day amount; only an explicit zero corrects that amount. Empty/header-only
or summary-only exports still fail the existing identity/scope validation.


Official export references: https://www.facebook.com/business/help/734933888443065 and
https://www.facebook.com/business/help/974763215942961 ; timezone reference
https://www.facebook.com/business/help/754049591334898 .

## Architecture and concurrency

Use two new tables only: reporting_accounts and report_imports, with concrete schema
below. Re-key existing lead/spend/cohort tables; reuse square_payments. Preserve legacy
Meta account scopes separately, including legacy ciphertext AAD and old store behavior.
No person graph, raw-file archive, draft table or separate queue service.

MetaExportParser owns bounded deterministic normalization. ReportImportService owns
Preview/Accept/ProcessPending. Preview reads a consistent revision and comparisons,
then seals a contact-free one-hour token using vault purpose report-preview:v1, binding
tenant, parser version, ordered file digests, metadata and revision. Browser retains
files; no draft writes. Acceptance checks existing tenant idempotency key/digest before
token expiry, then validates exact files and seals minimum normalized payload with
report-import:<UUID>:v1. First account creation is tenant-unique and checks settings.
Concurrent first submissions resolve the same context; no orphan accounts.

Process oldest queued or recoverable processing batch under per-account session advisory
lock, using the same connection for commit. Recheck revision, atomically upsert all facts,
advance revision and status, clear temporary encrypted payload. Recover after process
death. Lost commit acknowledgement requires reread before failure; accepted requests
retain stable IDs/bodies even after expiry/restart. Source changed since review fails
source_changed and asks for new preview. No successful import is applied twice.

RunReportImports checks startup and every minute. UploadedLeadRefreshService checks
due work every minute, refreshes unchanged successful accounts after 24h, failures after
1h, new source/merchant promptly. Persist attempt before work, bounded 15-minute run,
recover interrupted attempts after timeout. Separate account refresh advisory lock from
short import lock, no row locks during network. Reuse SquareService.CollectReporting,
full initial/all-location history, five-minute payment-update overlap, every page and
all retained payment-linked customer rechecks. Overlay validated changes, decrypt minimum
contacts, call existing matcher; publish payments/cohorts/checkpoint/header atomically.
Check source revision, timezone, current Square merchant/connection/generation/status
including credential renewal result. On concurrent source change discard/reschedule,
not provider failure. On failure only record scoped attempt/reason; keep prior results.
Lock order: worker advisory lock, then account row, then Square connection row in final
short transaction. Do not acquire Square session locks inside publication transaction.

Read handlers use tenant-scoped consistent snapshots, no contact decryption/provider
calls. Old merchant results are never exposed after merchant change. Freshness derives
from saved results and scoped failure/24h age, not generic Square ingestion. Upload/spend
freshness is separate. Disable default Meta reporting/test loops in application wiring;
legacy services/data remain usable for compatibility tests, not a second runtime mode.
Retain ordinary Square ingestion. No new mandatory env variables or dependencies expected.

## Commit 1 — durable upload reporting backend

**Outcome:** authenticated APIs accept/recover uploads and expose saved matching results
without Meta credentials. Existing UI stays buildable until next commit; backend contracts
are completely verified independently. Schema and all affected callers move together.
**Depends on:** none.

**Files:** create db/migrations/000008_report_uploads.{up,down}.sql (number provisional),
db/queries/report_imports.sql, internal/store/report_imports.go,
internal/store/uploaded_reporting.go, internal/service/meta_export_parser.go,
internal/service/report_imports.go, internal/service/reporting_sources.go,
internal/service/uploaded_reporting.go, internal/handler/report_imports.go,
internal/handler/reporting_sources.go, internal/handler/dashboard.go,
internal/background/report_uploads.go. Modify db/queries/meta_reporting.sql,
internal/store/meta_reporting.go, internal/store/meta_reporting_session.go,
internal/store/models.go and affected sqlc output; internal/service/lead_report.go,
internal/service/meta_reporting.go and reporting_test_mode.go only for legacy ownership
compatibility; internal/httpapi/router.go and errors.go, internal/app/app.go.
Create internal/integration/report_uploads_test.go, report_uploads_recovery_test.go,
uploaded_reporting_test.go, report_uploads_migrations_test.go; add sanitized fixtures
under internal/integration/testdata/report_uploads/ and fixture provenance README.md.
Adjust existing reporting migration/service tests affected by intentional ownership/API
changes, not their behavioral guarantees. Track this implementation-plan.md.

**Changes:**
1. Before migration allocation inspect latest main/parallel delivery migrations (local
   main currently ends000007, delivery000006). Fetch origin/main without resetting this
   branch; inspect actual dirty files in delivery worktree and communicate overlap to
   user before collision. Own reporting migration; use next free number and update plan
   filename if occupied. Shared app/router/sqlc edits stay narrow, no lockfile churn.
2. Add schema and transactional store operations below. Backfill every legacy context
   appearing in facts, including old account scopes beyond current selection. Update
   legacy insert/upsert/conflict targets to resolve/create meta_api reporting ownership;
   preserve old encryption purposes. Keep required new FKs satisfied by every writer.
   Down migration refuses when upload-owned facts exist instead of deleting them.
3. Implement parser, safe diagnostics, revision-bound preview and durable acceptance
   APIs; no provider calls and no raw disk spooling. Stream with total bounds before
   allocations; 1–10 files,25MiB,100k rows, bounded metadata/header/token/diagnostics.
   Never return raw rows/contact values or arbitrary header strings in errors. Sanitize
   filenames to basenames, length-limit, render as text only; never log filenames/bytes.
4. Implement import worker recovery and automatic Square-only saved-result refresh.
   Reuse vault and matcher; do not copy matching logic or create delivery candidates.
5. Implement source/import status and dashboard read. Preserve nullable totals, scope,
   dates and stale states specified below. Register authenticated routes and workers
   independent of Meta configuration; existing Square OAuth/routes remain unchanged.
6. Add contract-derived tests alongside implementation. Test real PostgreSQL through
   HTTP/services and public read paths, HTTP provider doubles and controllable clock;
   never internal collaborator mocks or private-function assertions.

**Tests:** preview causes no observable source/report changes; remove/replace/cancel;
encoding/BOM/delimiters/quoted Unicode/IDs/invalid times/amounts/size bounds; organic and
unknown exclusion; missing contact unverified; multi-file all-or-none; exact duplicates,
conflicting duplicates, revised lead evidence/spend and shorter uploads; explicit zero
versus absent/empty; known account/timezone mismatch; no Meta config required; leads
before spend and uploads before Square. Accepted retries after expiry, lost response,
process restart, parallel first submits, two workers, queued revision conflict and crash
around publication. Verify via returned IDs/status/source/report, not database peeking.
Test migration from populated legacy data using public old service reads, decryptable
contacts and continued legacy writes; new upload context starts empty.
Matching: prior payers, duplicate consistent customers, conflicting shared phones,
missing contacts, lead/payment equal/uncertain time, deposits/balances, later payment
updating old cohort, repeated refresh no duplicate money; page2 failure preserves previous
report; customer changes; expired/decrypt-failed credentials; new location; merchant
switch; refresh/import race; 24h freshness/1h retry/restart; tenant isolation everywhere.
Sparse coverage: valid nonempty daily file with confirmed full-month period but rows
on only two days is accepted; missing days contribute zero when no older facts exist.
An explicit range outside supplied coverage stays unavailable. Reupload a shorter or
sparse correction without erasing older keys; explicit zero replaces an existing key.
Spend population: include an ad with no uploaded lead records; its full amount must
contribute through GET /api/v1/dashboard. Repeat its file without duplicate money and
revise the same ad/day amount to prove replacement independent of the lead-ID set.
Read: DST/month boundaries,3completed months,disjoint/partial periods, zero denominator,
independent spend/mixed-currency revenue, queued new revision does not extend saved
coverage. Historical imports remain ineligible for delivery through existing payment
read interface. Assert no Meta network requests in upload paths.

**Verification:** make generate-check; make format-check; make lint; make typecheck;
make test; make build VITE_CLERK_PUBLISHABLE_KEY=pk_test_mithril_verification.
Docker-backed integration tests must execute, not skip; use disposable test DB, never
main/local user database. Record actual failures/skips. Inspect full diff and run fresh
cold implementation review before explicit commit approval.
**Commit message:** Add durable uploaded reports and Square-only reconciliation

## Commit 2 — Data page, export tutorial and two-answer overview

**Outcome:** users can complete export/review/import/recovery and read both answers.
**Depends on:** commit1. **Boundary benefit:** review/browser-test the user workflow
separately from durable storage/migration and provider concurrency; backend already works.

**Files:** create web/src/pages/DataPage.tsx, DataPage.test.tsx,
web/src/components/ReportUploadPanel.tsx, ReportUploadPanel.test.tsx,
web/src/components/ExportInstructions.tsx, web/src/api/ReportingApi.ts,
ReportingApi.test.ts, reportingSchemas.ts. Modify web/src/api/http.ts and ApiError.ts,
DashboardApi.ts, DashboardApi.test.ts, dashboardSchemas.ts; web/src/pages/DashboardPage.tsx
and tests, web/src/components/ProtectedShell.tsx, web/src/App.tsx and App.test.tsx,
web/src/dates.ts, styles.css. Update existing mock HTTP fixtures under web/src/test and
web mock modes where they implement superseded dashboard contracts. Remove unused old
MetaPerformanceCard/SquareCoverageCard or leave only if another actual caller requires
them. Update docs/api.md, docs/mvp.md, docs/projects.md intentionally for upload release.
Add only safe cropped tutorial screenshots under web/public/report-uploads/ if useful.

**Changes:**
1. Add validated multipart request handling (browser sets boundary) with 200 preview
   and202 acceptance support, actionable409/410/413/415 errors. Preserve same UUID key,
   token and files for uncertain submit retries; re-preview after real content edits.
2. Replace Connections navigation with Data, reuse Square connection actions; keep
   /connections callback alias preserving query messages/date context. Remove payment
   delivery navigation/metrics from this release's user flow, preserve unrelated backend.
3. Implement independent lead/spend panels: tutorials, multiple-file chooser, dates and
   remembered timezone, per-file diagnostics, explicit review/import, cancellation,
   processing, success and failed retry retaining old source state. No currency control,
   manual spreadsheet editing or mandatory Meta account ID. Poll pending statuses only,
   abort on unmount, recover status from sources after return. Source/import success
   is distinct from matching completion; refresh overview after publication.
4. Replace overview with converted/verified people, conversion rate, unverified
   submissions, lead-form spend and matched gross revenue, actual/requested dates and
   payment as-of. No Meta-attributed revenue or optimization metrics. Support each
   group's null/zero/stale states independently and shorten only default date range.
5. Implement verified tutorial steps above; include 90-day lead export limit, all-form
   reminder, Instant Forms spend filter and no Results/active-only restriction. Explain
   exported filter cannot be verified from CSV; confirmed export dates define coverage,
   and older unavailable lead history cannot be reconstructed by this integration.
6. Keyboard labels, associated errors, focused review/error headings, live progress,
   responsive cards and safe plain-text filenames. Update durable docs to supersede
   automatic Meta prerequisite and old response contracts; do not delete history.

**Tests:** use rendered UI with real request/schema layer and network boundary doubles.
Initial/no Square, lead-only results, missing spend, batches with one invalid file,
replacement/re-preview, cancel leaves data, pending doubleclick prevention, lost submit
response retry same key,409/410 recovery, navigated-away/resumed processing, retained
last report on failure, timezone askedonce/no currency selector, explicit dates/gaps,
zero/null/rate, independent stale currency states, callback alias, auth failure and
mobile keyboard/focus. Update old tests to two-answer contract, no internal hook mocks.
**Verification:** make verify (includes Docker build); npm --prefix web run verify:mock-boundary.
Use Playwright MCP with persistent ~/.codex/browser-profiles/playwright-testing, visible
browser; run/manage API+frontend for user. Exercise synthetic paid fixtures through real
API/DB and Square sandbox or HTTP sandbox double; verify100+200 matched receipts count
one customer/$300, unrelated payment excluded, repeat unchanged, revised spend replaces,
failed refresh retains results. Exercise actual organic lead export exclusion and actual
empty spend rejection. Save safe screenshots desktop/mobile. Do not substitute personal
browser if MCP unavailable. Distinguish synthetic fixture proof from populated live
Ads Manager comparison still outstanding. Run readability-review and fresh cold review;
commit only after explicit approval.
**Commit message:** Add report uploads and focused lead results interface

## Completion and coordination

Feature base is recorded before implementation; current inspected HEAD0cf9153. Existing
untracked .playwright-mcp/ diagnostics are not feature changes; do not include them.
Only implementation-plan.md is tracked from pipeline; intermediate artifacts ignored.
After two approved commits run required fresh whole-feature integration review from
recorded base. Do not deploy/publish/pilot implicitly. Report tests actually executed,
carried live comparison, and dashboard GET interface. Original export fixtures contain
only authorized synthetic data; scrub IDs/names while preserving encoding/header shapes
and label modified fixtures synthetic, retain untouched original only locally.

## Upstream impact and assumptions

Appended verified export evidence to requirements/interface/data-models/HLD. This plan
makes empty-file rejection explicit. After the first critique, the user authorized
proceeding with assumptions and accepted confirmed-period coverage for sparse exports.
Live comparison remains follow-up verification, not a blocker. Test
marker absence and populated daily rows remain carried provider verification, not a
claim of implementation validation. One account context/tenant,English exports/USD,
supplied export periods and tutorial-selected population are the supported boundary.
No application code has been changed at planning time.

## Exact HTTP contract

The following contract is embedded so ignored planning artifacts are not dependencies.

## `GET /api/v1/reporting/sources`

Headers: required `Authorization: Bearer <Clerk session token>`. Tenant comes from
that session; no tenant parameter is accepted. Path/query parameters: None.
Request body: None. Responses use `Cache-Control: no-store`.

Success `200`:

```json
{
  "timezone": "America/Denver",
  "currency": "USD",
  "square": {
    "status": "current",
    "payments_checked_through": "2026-10-09T18:00:00Z",
    "reason": null
  },
  "leads": {
    "latest_import": {
      "id": "9cde47ab-a726-452c-845d-736483ff11e5",
      "status": "succeeded",
      "submitted_at": "2026-10-09T17:00:00Z",
      "completed_at": "2026-10-09T17:01:00Z",
      "reason": null
    },
    "last_successful_import_at": "2026-10-09T17:01:00Z",
    "uploaded_periods": [{"start_date": "2026-09-01", "end_date": "2026-09-30"}]
  },
  "spend": {
    "latest_import": null,
    "last_successful_import_at": null,
    "uploaded_periods": []
  }
}
```

`timezone` is null before established; currency is always USD. `square.status` is
`not_started`, `processing`, `current`, `stale`, or `failed`; its timestamp is null
until reporting history has been successfully checked. Reasons are null or
`square_connection_required`, `square_reauthorization_required`, `square_refresh_failed`,
`refresh_overdue`. Ordinary Square connection details/authorization continue to use
existing `/api/v1/connections` endpoints without a new duplicate contract.

Both upload groups have the same shape. Successful file import and completed Square
matching are separate: new uploaded coverage may be ahead of the last published
matching results. Latest-import status is `queued`, `processing`,
`succeeded`, or `failed`. Dates describe supplied exports, not verified whole-account
coverage. Preserve gaps; a failed latest attempt does not clear successful periods.

Errors: `401 unauthenticated`, `403 forbidden`, `503 service_unavailable`, `500 internal`.
Each uses the existing envelope:

```json
{"error":{"code":"unauthenticated","message":"Authentication is required.","request_id":"request-correlation-id"}}
```

## `POST /api/v1/reporting/imports/preview`

Headers: required bearer authorization; `Content-Type: multipart/form-data` with
boundary. Path/query parameters: None. Request parts:

- `kind`: required text, `leads` or `spend`; one kind per batch.
- `files`: repeated required CSV file parts, 1–10 files, at most 25 MiB total file
  bytes and 100,000 total data rows. No ZIP or spreadsheet-workbook uploads.
- `metadata`: optional JSON part, shape below. File indexes are zero-based multipart
  file order. Missing metadata is detected or returned as required for review.
  Currency and tenant fields are not accepted.

```json
{
  "timezone": "America/Denver",
  "files": [
    {"file_index": 0, "start_date": "2026-09-01", "end_date": "2026-09-30"}
  ]
}
```

Timezone must be a valid IANA name. Saved timezone is reused; a conflicting explicit
value or export timezone is an error, not a silent settings change. Dates must be
provided together, inclusive YYYY-MM-DD, start <= end. Use actual export metadata
when present; individual row timestamps do not certify the export period. Caller
metadata cannot override a contradictory explicit export currency/date/account value.

Success `200` (including files needing correction):

```json
{
  "ready": true,
  "preview_token": "opaque-review-token",
  "expires_at": "2026-10-09T19:00:00Z",
  "kind": "leads",
  "timezone": "America/Denver",
  "currency": "USD",
  "required_fields": [],
  "files": [{
    "file_index": 0,
    "filename": "facebook-leads.csv",
    "row_count": 120,
    "start_date": "2026-09-01",
    "end_date": "2026-09-30",
    "period_source": "provided",
    "errors": [],
    "warnings": []
  }],
  "summary": {
    "new_records": 100,
    "updated_records": 5,
    "unchanged_records": 10,
    "excluded_records": 5,
    "excluded_by_reason": {"organic": 5}
  }
}
```

`ready=false` means at least one blocking error/required field; `preview_token` and
`expires_at` are null. Unknown dates/timezone/counts are null, never fabricated zero.
`period_source` is `export`, `provided`, or null. `required_fields` is an array such as
`["timezone", "files.0.start_date", "files.0.end_date"]`. Counts represent canonical
submission IDs or ad/day records, not matched people or conversion results. Duplicate
records in the batch are resolved only when consistent; contradictory same-ID records
are blocking rather than dependent on file order. Summary counts are null if the batch
cannot be classified. Explicitly non-USD spend blocks import; no currency prompt.

File errors/warnings have this shape, with safe explanations and no cell values:

```json
{"code":"missing_column","message":"The lead ID column is missing. Download a new lead export.","row":null,"column":"id"}
```

Row is a one-based data-row index, excluding the header. File diagnostic codes:
`unsupported_export`, `missing_column`, `invalid_row`, `invalid_date`, `invalid_amount`,
`unsupported_currency`, `conflicting_record`, `account_mismatch`, `timezone_mismatch`,
`date_range_mismatch`, `missing_contact`, `unknown_source`, `test_submission`, `organic`.
A missing contact is a warning/unverified submission, not automatically a malformed file.
No actual contact values, raw lines or provider credentials are returned.

Preview makes no report changes. A ready token is tenant-bound, expires after one
hour, and binds the reviewed file bytes, metadata and source revision. Replacing or
removing a file requires previewing the remaining batch again. Cancel needs no endpoint.

Errors: `400 invalid_request` (invalid multipart/metadata), `413 upload_too_large`,
`415 unsupported_media_type`, `401 unauthenticated`, `403 forbidden`,
`503 service_unavailable`, `500 internal`. All use the existing envelope:

```json
{"error":{"code":"upload_too_large","message":"Upload at most 10 CSV files, totaling no more than 25 MiB and 100,000 rows.","request_id":"request-correlation-id"}}
```

## `POST /api/v1/reporting/imports`

Headers: required bearer authorization, required `Idempotency-Key` UUID, required
multipart Content-Type. Path/query parameters: None. Request parts:

- `preview_token`: required text returned by a ready preview.
- `files`: the same file bytes and file order reviewed by that preview.

No metadata override is accepted; the token identifies the reviewed metadata.

Success `202`:

```json
{
  "id": "9cde47ab-a726-452c-845d-736483ff11e5",
  "kind": "leads",
  "status": "queued",
  "submitted_at": "2026-10-09T18:10:00Z"
}
```

Repeating an accepted request with the same key/content returns the same import ID
and original acceptance body, including after token expiration. A changed body under
the same key conflicts. Accepted imports apply all reviewed files or none; previously
published results remain readable while processing. Upload acceptance does not mean
Square matching has completed. No Square or Meta connection is needed to accept files. A later spend upload updates
explicit ad/day records; omitted ads/days do not erase previous imports. Explicit
zero rows can correct prior nonzero values.

Errors: `400 invalid_request`, `401 unauthenticated`, `403 forbidden`,
`409 preview_changed` (files/metadata/source changed; review again),
`409 idempotency_conflict`, `410 preview_expired`, `413 upload_too_large`,
`415 unsupported_media_type`, `503 service_unavailable`, `500 internal`.
All use the existing envelope:

```json
{"error":{"code":"preview_changed","message":"The upload needs to be reviewed again before importing.","request_id":"request-correlation-id"}}
```

## `GET /api/v1/reporting/imports/{import_id}`

Headers: required bearer authorization. Path: required import UUID. Query: None.
Request body: None. Responses use `Cache-Control: no-store`.

Success `200`:

```json
{
  "id": "9cde47ab-a726-452c-845d-736483ff11e5",
  "kind": "leads",
  "status": "succeeded",
  "submitted_at": "2026-10-09T18:10:00Z",
  "completed_at": "2026-10-09T18:10:02Z",
  "files": [{"filename":"facebook-leads.csv","row_count":120,"start_date":"2026-09-01","end_date":"2026-09-30"}],
  "summary": {"new_records":100,"updated_records":5,"unchanged_records":10,"excluded_records":5,"excluded_by_reason":{"organic":5}},
  "failure": null
}
```

Status: `queued`, `processing`, `succeeded`, `failed`. Completed time is null while
pending. Failed import has `failure` shaped as
`{"code":"import_failed","message":"The import could not be completed. Please upload the files again."}`;
`source_changed` instead asks for a new preview. Failure never exposes internal errors.
Success refers to imported facts. Square checking/calculation readiness is separately
visible in source status and dashboard availability, including when Square is absent.

Errors: `400 invalid_request` (malformed UUID), `404 not_found` (also another tenant's
ID), `401 unauthenticated`, `403 forbidden`, `503 service_unavailable`, `500 internal`.
All use the existing envelope:

```json
{"error":{"code":"not_found","message":"The requested resource was not found.","request_id":"request-correlation-id"}}
```

## `GET /api/v1/dashboard`

Headers: required bearer authorization. Path: None. Optional query `start_date` and
`end_date`, inclusive YYYY-MM-DD; both supplied or both omitted, start <= end. Omission
selects the last three completed calendar months in the saved reporting timezone.
Request body: None. Responses use `Cache-Control: no-store`.

Success `200`:

```json
{
  "label": "Results for uploaded leads",
  "date_range": {"start_date":"2026-07-01","end_date":"2026-09-30","timezone":"America/Denver"},
  "actual_date_range": {"start_date":"2026-09-01","end_date":"2026-09-30"},
  "lead_uploaded_periods": [{"start_date":"2026-09-01","end_date":"2026-09-30"}],
  "spend_uploaded_periods": [],
  "payments_checked_through": "2026-10-09T18:00:00Z",
  "results_updated_at": "2026-10-09T18:11:00Z",
  "leads": {
    "status":"current","reason":null,
    "verified_count":100,"converted_count":25,"conversion_rate":0.25,
    "unverified_submission_count":4,"unverified_reasons":{"missing_contact":4}
  },
  "spend": {"status":"unavailable","reason":"not_uploaded","money":null},
  "revenue": {"status":"current","reason":null,"money":{"amount_minor":750000,"currency":"USD"}},
  "notes": ["Results describe uploaded leads, not every lead in your Meta account.","Revenue includes gross Square payments collected after those leads; recent leads may still convert."]
}
```

This implements the previously unimplemented frontend URL with the approved two-answer
response; the old frontend Meta-attribution/delivery response shape is superseded.

Group status is `current`, `stale`, or `unavailable`. Reasons: null, `not_uploaded`,
`timezone_required`, `outside_uploaded_periods`, `processing`,
`square_connection_required`, `square_reauthorization_required`, `square_refresh_failed`,
`refresh_overdue`, `mixed_currency`. An unavailable group's counts/money/rate are null;
a known zero is numeric zero. Rate is a fraction from 0 to 1 or null when no verified
leads exist. Unverified reason counts use the existing matching service's safe reasons.

`current` means successful processing for the supplied period; it does not mean recent
Meta data was fetched. Stale values retain their last successful as-of timestamp and lead coverage. While
new leads await matching, prior values are stale with reason `processing`; do not
label them as results for the newly imported coverage.
Spend/revenue are gross USD minor units; non-USD matched receipts make revenue unavailable
without hiding conversions. Missing spend never blocks leads/revenue. Spend is evaluated
for the actual lead period shown, never silently compared over a different period.

For an omitted range, `actual_date_range` may be the most recent contiguous uploaded
lead period within the requested three months; show the shorter range explicitly.
An explicit range is never silently truncated: incomplete lead coverage makes lead and
revenue totals unavailable. Spend availability is assessed independently. Uploaded-period
arrays preserve gaps. An unconfigured report returns nullable timezone and null default
dates/actual range with `timezone_required`, not dates guessed from the server timezone.
Payments/results timestamps are null before successful processing. Counts never claim
that a missing Square match proves there was no payment outside identifiable history.

Errors: `400 invalid_date_range`, `401 unauthenticated`, `403 forbidden`,
`503 service_unavailable`, `500 internal`; source/credential unavailability is a `200`
with the group availability above, not an HTTP error. All errors use the existing envelope:

```json
{"error":{"code":"invalid_date_range","message":"Provide both dates in YYYY-MM-DD format, with the start on or before the end.","request_id":"request-correlation-id"}}
```

## Concrete storage specification



### `reporting_accounts` — new

A reporting account is the tenant-owned context for a set of lead/spend inputs. It is
not an OAuth connection and contains no Meta token.

| Field | Type / nullability | Meaning |
|---|---|---|
| `id` | uuid PK, default generated | Stable internal identity; never a fabricated Meta ID. |
| `tenant_id` | uuid not null FK tenants | Owner. |
| `source_kind` | text not null | `upload` or `meta_api`; separates old facts from uploaded facts. |
| `meta_ad_account_id` | text nullable, nonempty if present | Genuine provider identity when established by export metadata or legacy state. |
| `legacy_meta_connection_id` | uuid nullable FK provider_connections | Legacy provenance only, not an upload prerequisite. |
| `timezone` | text nullable | Validated IANA zone; null until first committed setup. |
| `currency` | text nullable for incomplete legacy metadata | Required USD for upload accounts; preserve actual currency for legacy accounts, null if unknown. |
| `source_revision` | bigint not null default 0 | Changes when committed source facts/settings change; does not change on ordinary Square refresh. |
| `created_at`, `updated_at` | timestamptz not null | UTC instants. |
| `square_checkpoint` | jsonb nullable | Versioned completed historical coverage: Square connection UUID, merchant ID, history bounds, locations, payment as-of. |
| `square_last_attempt_at`, `square_last_complete_at` | timestamptz nullable | Reporting-specific Square attempt/success. |
| `square_failure` | jsonb nullable | Safe reason plus Square connection/merchant scope of that failure. |
| `published_report` | jsonb nullable | Versioned saved-result header: source revision, timezone/currency, Square connection/merchant, payment as-of, published time, and lead periods used. |
| `report_failure` | jsonb nullable | Safe reason and failed input revision/scope; does not replace published header. |

One upload account per tenant (partial unique index on tenant where source_kind is
upload). Multiple legacy account records are permitted to preserve historical scopes.
Unique legacy `(legacy_meta_connection_id, meta_ad_account_id)` where source_kind is
meta_api. Add unique `(tenant_id,id)` to support composite tenant-owned import FKs.
Check upload currency = USD, legacy provenance present for meta_api, currency ISO shape,
revision >= 0; validate structured checkpoint/header versions at the store boundary.

The supported UX still uses one ad-account context per tenant. When exports omit an
account ID, keep it null rather than deriving it from a lead/ad ID or copying arbitrary
OAuth configuration. Reject contradictory known account IDs. Lead-only exports cannot
prove their entire account membership: do not claim that validation has done so. This
is an input limitation, not a reason to add a compulsory Meta login or manual ID field.
A later discovered account ID identifies the existing context without changing its
internal ID. Multiple independent accounts/account switching are not added here.

A remembered timezone cannot change silently after data is committed. A conflicting
export is a validation error. An offset on one lead is not an IANA timezone.

### `report_imports` — new

| Field | Type / nullability | Meaning |
|---|---|---|
| `id` | uuid PK | Public import identifier. |
| `tenant_id`, `reporting_account_id` | uuid not null | Composite FK to reporting_accounts owner/context. |
| `kind` | text not null | `leads` or `spend`. |
| `idempotency_key` | uuid not null | Unique within tenant. |
| `request_digest` | bytea not null, 32 bytes | Digest of exact submitted preview token and ordered files; identifies retries without storing originals. |
| `preview_revision` | bigint not null | Revision reviewed by user. |
| `parser_version` | integer not null | Accepted normalization/export interpretation version. |
| `status` | text not null | queued, processing, succeeded, failed. |
| `submitted_at` | timestamptz not null | Stable original acceptance time. |
| `completed_at` | timestamptz nullable | Terminal status time. |
| `files` | jsonb not null array | Bounded per-file summaries and scope evidence described below. |
| `summary` | jsonb not null object | Reviewed counts and safe exclusion reasons; not contact values. |
| `payload_ciphertext`, `payload_nonce`, `payload_key_version` | bytea/bytea/text nullable together | Sealed normalized input while queued/processing. |
| `failure_code` | text nullable | Safe terminal reason, not raw exception/provider text. |
| `applied_revision` | bigint nullable | Resulting source revision, only on success. |

Unique `(tenant_id,idempotency_key)`. FK `(tenant_id,reporting_account_id)` enforces
ownership. Checks enforce kinds/status, nonnegative counts/revisions, all-or-none
ciphertext, terminal timestamp agreement, failure-code agreement and success revision.
Pending records require a sealed payload; terminal records clear it atomically.
Indexes `(reporting_account_id,kind,submitted_at DESC,id)` for latest state and a
partial queued/processing index for restart recovery. The execution-lock mechanism
belongs to high-level design, not a separate job table.

`files` is a bounded array (maximum 10) of typed entries:

- file index and sanitized basename, raw-byte digest, data row count;
- inclusive start/end local dates and `period_source` (export/provided);
- export variant/parser evidence needed to understand currency and source;
- form IDs for lead exports and ad IDs for spend exports when actually established;
- nullable actual provider account ID;
- safe diagnostic codes/counts (no arbitrary header/cell text).

Store the normalized minimum lead identity/contact/source facts or ad/day spend in
the sealed payload, not raw CSVs or custom-question answers irrelevant to matching.
Payload envelope is a JSON object accepted by the existing vault. Seal with tenant
binding and purpose `report-import:<import UUID>:v1`. Remove payload on success/failure;
keep metadata and idempotency identity while the import exists. Do not delete metadata
on a short TTL and unexpectedly break an accepted retry or coverage history.

Preview has no database model: return an authenticated opaque token containing only
bounded review metadata/digests, account/revision, kind, parser version, reviewed counts
and one-hour expiry. Original files remain in the browser until submit. Exact signing
or sealing uses the existing vault/keyring and is settled in high-level design; never
send normalized contacts back in a token. A token must work across process restart.

### `meta_lead_submissions` — adapt ownership

Preserve submission fields, source checks and sealed minimal contact evidence.
Add required `reporting_account_id` FK after backfilling legacy rows. New PK is
`(reporting_account_id,lead_id)`; Meta lead IDs are normalized before this key is used.
Keep legacy `connection_id` and `ad_account_id` nullable as original provenance/AAD
inputs, not an ownership requirement for uploads. New upload rows do not require them.
Add nullable `last_import_id` with an account-scoped FK to report_imports and
`contact_format` discriminator (`legacy_v1`, `upload_v1`). Existing rows use legacy_v1.

Index `(reporting_account_id,submitted_at,lead_id)`. For upload_v1, seal contacts under
`reporting-upload-lead:<reporting account UUID>:<lead ID>:v1`, in addition to vault
 tenant binding. Legacy_v1 continues using its exact old connection/account/lead
purpose string. Never change old AAD merely by changing the foreign key. On subsequent
legitimate rewrite, re-seal under the chosen format and update its discriminator in
the same transaction. Corrupt/undecryptable evidence fails matching safely.

Retain organic/test/unknown facts when accepted so exclusions are reproducible. Paid
facts still require ad/form identity. No lead is deleted solely because absent from a
shorter subsequent export. Within a batch, contradictory values for one key fail
validation; across successful later uploads, the reviewed newer record replaces the
old evidence. Observed time records import publication, not a Meta fetch time.

### `meta_lead_form_daily_spend` — adapt ownership and form constraint

Add required `reporting_account_id` FK and nullable account-scoped `last_import_id`.
PK becomes `(reporting_account_id,ad_id,report_date)`. Retain old connection/account
columns nullable for legacy provenance; form_id becomes nullable because an ad-level
spend export may not supply it. Never invent a form ID or require an ad to have leads
before storing its spend. A supplied form ID remains nonempty.

Keep `report_date date`, nonnegative `amount_minor bigint`, ISO currency, observed
instant and ad identity. Upload spend must be USD. Index `(reporting_account_id,
report_date,ad_id)` supports range aggregation. Upsert exact ad/day keys, never add a
second copy. Omitted ads in another export are not silently deleted: users may upload
files for different selections. Only an explicit corrected zero for the same key
replaces an old amount with zero; omission is not evidence that old spend vanished.

Lead-form classification must come from supported export evidence/tutorial-selected
scope, not joining only to ads found among uploaded leads. The exact supported spend
export remains a provider-validation prerequisite for the implementation plan.

### `square_payments` — reuse

No second reporting payment table. Preserve the existing connection/payment key,
merchant ID, gross amount/currency, timing evidence and encrypted customer contacts.
Square payment encryption purpose remains connection + merchant + payment ID and
therefore does not depend on a Meta connection. Reporting-only historical inserts
retain `eligibility=reporting_only`; uploads cannot activate tracking or delivery.

Square state is scoped to the active Square merchant/connection and credential
generation during refresh. Reconnection to another merchant must not expose totals
from the previous merchant. Do not interpret an old source revision or same tenant
alone as proof that payment histories can be combined.

### `meta_lead_cohort_daily_results` — retain saved outcomes

Add required `reporting_account_id` FK, backfill legacy rows, and replace the Meta
connection/account prefix of the PK with reporting_account_id. Retain Square
connection UUID, merchant ID, cohort_date, counts, unverified reasons, nullable revenue
and currency checks. Old Meta identity columns may remain nullable provenance during
transition. All outcome rows correspond to `published_report`; saved results are not
independently labeled with current upload coverage before recomputation finishes.

Replace the entire result set for the matching scope atomically with the published
header after successful matching. The header snapshots the source revision and lead
periods used, so newly imported facts cannot silently expand an older report's coverage.
Spend facts can publish independently of matching; read their successful imported
coverage separately and compare only matching calendar ranges. Stale matching keeps
its saved counts, original coverage and payment as-of time.

## Relationships, coverage and constraints

Tenant owns reporting accounts; account owns imports, leads, spend and results.
Imports reference no contact/customer model. Lead/result deduplication and matching
remain derived; no persisted person graph is introduced. Add unique `(reporting_account_id,
id)` on imports for last_import composite FKs. Every store path validates tenant
ownership before accessing an account/import, including requests with guessed UUIDs.

Uploaded coverage is the union of date intervals on successful imports, with source
identities retained per file. It means dates supplied by those exports, never all-form
or all-ad completeness. Keep disjoint intervals; do not fill gaps from min/max dates.
A header-only file cannot certify a known zero without sufficient scope/date evidence.
If source metadata is missing/ambiguous, retain that limitation and do not infer a
complete zero. Detailed export evidence rules must be established with real fixtures.

Lead and spend imports publish independently and atomically with their success marker
and source_revision. A failed batch contributes no facts or periods. New matching
results and Square reporting evidence publish atomically; failure changes only scoped
attempt/failure metadata. Read published header and rows in one consistent snapshot.

Integer minor units and nullable result fields remain. Overflow is an error. A zero
is distinct from unavailable; zero verified denominator yields null rate on read.
Normalize provider ID prefixes only for verified supported export formats; do not strip
arbitrary characters and accidentally merge unrelated records.

## Existing data and migration

Do not edit migration 000007 already deployed. At implementation, inspect main and
parallel branches before allocating the next number (local latest is 000007).

Backfill legacy reporting_accounts for every distinct existing connection/ad-account
pair referenced by facts, results or a saved checkpoint; derive tenant ownership from
the existing connection. Preserve old currency, timezone and checkpoint provenance
where established. Missing old metadata remains unknown, not assigned USD/default zone.
Backfill new ownership FKs before changing primary keys/nullable connection columns.
Preserve legacy encrypted context exactly; verify decryptability through the reporting
interface. Do not drop provider credentials, old checkpoint fields or old facts as
incidental cleanup.

Upload accounts are separate from preserved meta_api contexts. Do not relabel old API
reads as user uploads or expose test data as real uploaded coverage. The new Data page
starts with Not uploaded yet until a successful upload. Legacy storage remains intact;
its records are not silently merged into the new uploaded-leads denominator. Existing
connection response compatibility remains until intentional follow-up changes.


## Follow-up export verification — 2026-10-10

In authorized test Ads Manager, cleared Instant Forms filter and selected Maximum:
All ads still shows zero results and first-campaign setup. No populated history exists
in this test account to compare active versus paused days. Did not access other accounts
or create/publish ads. Downloaded /tmp/flywheel-spend-with-summary.csv via Customize
export with Include summary totals and Include deleted ads that contain delivery data.
The empty output is byte-equivalent to the earlier empty export, with blank dates and
zero IDs. This confirms empty-account behavior only, not populated sparse-day semantics.

Read Meta's official export help in authenticated browser:
https://www.facebook.com/business/help/393890194130036 . It confirms quick CSV export
includes summary totals but excludes deleted campaign data by default. Tutorial must
use Customize export and explicitly include deleted ads with delivery data and summary
totals. The dialog explicitly states Conversion location cannot be downloaded.
No official statement on omitted zero-spend days was found. Follow-up verification uses one populated
daily export spanning active and inactive dates, compared with Ads Manager's same-scope
period total. A draft/unpublished ad cannot substitute: export dialog excludes unpublished
ads. Real paid data access or ad spending requires separate authorization; neither occurred.
