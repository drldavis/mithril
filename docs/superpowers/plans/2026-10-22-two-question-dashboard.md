# Two-question Dashboard Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox syntax for tracking.

**Goal:** Ship a real, automatic Meta/Square reporting dashboard answering lead conversion and gross revenue versus ad spend, with the landing page's theme and no obsolete upload/delivery product paths.

**Architecture:** Keep background collection, encrypted matching evidence, and transactional saved reports. Update the matching definition, version existing aggregates, expose an authenticated saved-report endpoint, and rebuild the React screens against that endpoint. Remove retired behavior at its call sites while retaining shared credential machinery and applied schema history.

**Tech Stack:** Existing Go/Echo/pgx/sqlc backend; React/TypeScript/Effect/Tailwind/Vite frontend; PostgreSQL; Clerk; Meta and Square APIs. No new application dependencies.

**Spec:** [Approved design](../specs/2026-10-22-two-question-dashboard-design.md).

## Global Constraints

- Automatic Meta reporting is authoritative. Include new and returning customers; a person converts once. All qualifying gross payments after the earliest qualifying lead count, including taxes/tips, without subtracting refunds.
- Lead dates define cohorts. Preserve deduplication, conservative identity/timing checks, minor-unit money, independent metric availability, and provider/account/tenant isolation.
- Preserve `/`, its waitlist, `/privacy`, authentication, credentials, and account authorization. Use the existing light landing theme, not the old dark/cyan dashboard.
- Request-time report reads never call providers, decrypt contacts, or rerun matching.
- Preserve applied migrations and stored records. No destructive data cleanup, production deployment, provider mutation for acceptance testing, or schema rollback is part of this plan.
- Start from the current on-disk snapshot, including existing uncommitted changes. Record baseline diffs; do not reset/stash or blanket-stage unrelated work. An isolated execution workspace must carry the authorized current snapshot, not just HEAD.
- Keep `output/` and `sites/` untouched. Preserve generated schema types that still arise from historical migrations; remove query sources and regenerate rather than hand-editing generated Go.
- Use `rg --no-config`. Where the default Go build cache is sandbox-blocked, use `GOCACHE=/private/tmp/mithril-jwks-go-cache`.
- Tests observe public services/HTTP/UI behavior; doubles are only at provider-network, clock, and filesystem boundaries. Historic database fixture setup is permitted; assertions read through the public report/API.
- The Clerk cache fix is complete in commit `412502d`; do not reimplement it. Keep its tests in final verification.
- The HTTP timeout investigation is recorded in the spec. Railway documents edge limits but not origin header buffering/deadlines. No timeout policy is added by this plan; record that deployment uncertainty in operations guidance.

## Review Focus

1. Version-one reports contain old customer exclusions: before recomputation, expose no old metrics as new results; preserve historical coverage and recoverability on failure (Task 1).
2. Rapid date changes and default ranges near timezone/month boundaries: display only the selected cohort's response and the server's actual covered dates (Tasks 2 and 4).
3. Prior customer plus repeat submissions/deposit/balance: count one person and each post-lead receipt once, with no pre-lead revenue (Task 1).
4. Removing legacy Square polling must preserve credential renewal, merchant identity, revocation handling, and reporting evidence collection (Task 3).
5. Retired routes, old mocks, stale docs, and local-only working files must not reintroduce old features or disappear through indiscriminate cleanup (Tasks 4–6).

## File and contract map

- `internal/service/lead_matching.go`: matching semantics.
- `internal/store/meta_reporting.go`, `internal/service/meta_reporting.go`, `internal/service/lead_report.go`: versioned saved reports, refresh/recomputation, and reads.
- `internal/handler/dashboard.go`, new `internal/handler/dashboard_response.go`: authenticated HTTP adapter and explicit JSON DTO.
- `internal/app/app.go`, `internal/httpapi/router.go`: real application composition and registered routes.
- `internal/service/connections.go`, `internal/service/square*.go`, `internal/background/square.go`: reporting-only connection status and credential maintenance.
- `web/src/pages/DashboardPage.tsx`, `ConnectionsPage.tsx`, `components/ProtectedShell.tsx`, `api/*`, `styles.css`: real reporting UI, setup, and shared landing theme.
- `web/mocks/*`: explicit development-only fixtures using the same new contract.
- README and current docs: one coherent product, setup, API, and validation description.

### Dashboard HTTP contract (shared by Tasks 2 and 4)

`GET /api/v1/dashboard` accepts either no dates or paired `start_date` / `end_date` in `YYYY-MM-DD`; the tenant comes only from the verified session. One-sided, malformed, or reversed ranges return `400 invalid_date_range`. Use the existing error envelope and `Cache-Control: no-store`.

The response has exactly these top-level fields:

```json
{
  "requested_range": {"start_date": "2026-07-01", "end_date": "2026-09-30"},
  "actual_range": {"start_date": "2026-07-01", "end_date": "2026-09-30"},
  "timezone": "America/Denver",
  "payments_checked_through": "2026-10-22T12:00:00Z",
  "results_updated_at": "2026-10-22T12:01:00Z",
  "leads": {
    "status": "current", "reason": null,
    "verified_count": 120, "converted_count": 34,
    "conversion_rate": 0.2833333333333333,
    "unverified_submission_count": 3,
    "unverified_reasons": {"identity_conflict": 3}
  },
  "spend": {"status": "current", "reason": null, "money": {"amount_minor": 240000, "currency": "USD"}},
  "revenue": {"status": "current", "reason": null, "money": {"amount_minor": 816000, "currency": "USD"}},
  "notes": []
}
```

Range objects and timezone are nullable when no account timezone exists and no explicit range was supplied; explicit valid requested dates are echoed even if coverage is unavailable. Actual range is null when not covered. Timestamps are nullable UTC RFC3339. Metric status is `current`, `stale`, or `unavailable`; reasons are nullable strings. Counts and money are null for unavailable metrics; an empty successful period has zero counts/money, rate null. Unverified reasons are always an object. Empty service strings become JSON null rather than invalid dates/timezones.

Keep existing provider failure reasons. Add `report_definition_changed` for a version-one report awaiting recomputation, `not_started` for an unstarted report, and `outside_coverage` for a valid explicit range outside saved coverage. Missing account setup uses `connection_required`. Do not discard current spend/conversion solely because revenue is unavailable due to currency.

`handler.NewDashboard(reporting *service.LeadReportService) *handler.Dashboard` consumes the existing public `Get(ctx, tenant, service.LeadReportQuery) (service.LeadReport, error)`. The DTO maps its fields; it does not become a second reporting engine.

### Connections HTTP contract (shared by Tasks 3 and 4)

`GET /api/v1/connections` returns `square: {status, merchant_name}` and `meta: {status, ad_account, last_reported_at, reporting_status, reporting_reason}`. Nullable detail fields remain explicit null. Square statuses remain disconnected/connected/needs_reauthorization. Meta additionally supports selection_required and reporting_authorization_required. Reporting statuses remain not_started/current/stale/failed.

Remove tracking, dataset presentation, and legacy Square sync timestamps from this response. Dashboard freshness is the saved automatic report's freshness. `PUT /api/v1/connections/meta/selection` returns `{status, ad_account}`. Keep dataset provisioning internally wherever the established system-user authorization flow needs it. Map the legacy internal delivery_authorization_required state to reporting_authorization_required at the outward boundary without rewriting persisted records.

## Task 1: Include returning customers and safely recompute saved reports

**Files:** Modify `internal/service/lead_matching.go`, `internal/service/meta_reporting.go`, `internal/service/lead_report.go`, `internal/store/meta_reporting.go`; update `internal/integration/meta_reporting_test.go`, `meta_reporting_matching_test.go`, `meta_reporting_failures_test.go`; create `internal/integration/meta_reporting_upgrade_test.go`.

**Interfaces:** Keep `ReportingRefreshService.RefreshTenant/RefreshDue` and `LeadReportService.Get`. Add `store.ReportingDefinitionVersion = 2` and `func (ReportingState) HasCheckpoint() bool` for same-scope, completed, supported version 1/2 checkpoints. `HasComplete()` additionally requires version 2. Only `HasComplete()` permits exposing aggregate results; `HasCheckpoint()` permits reuse of saved input coverage/checkpoints during refresh.

- [ ] Add public-service fixture tests: prior payment 5000, qualifying lead, later deposit 2000 and balance 3000 => verified 1, converted 1, rate 1, revenue 5000. Prior-only customer => verified 1, converted 0, revenue 0. Duplicate lead and repeated payment observations do not increase totals. A later payment outside the cohort's month updates that cohort. Retain conflict/timing/currency/overflow tests.

  Name the primary regression `TestMetaReportingReturningCustomerCountsPostLeadReceipts`; after provider setup and `RefreshTenant`, its public read asserts:

  ```go
  got, err := f.report.Get(ctx, f.square.tenant, service.LeadReportQuery{})
  if err != nil || got.VerifiedLeadCount == nil || *got.VerifiedLeadCount != 1 ||
      got.ConvertedLeadCount == nil || *got.ConvertedLeadCount != 1 ||
      got.ConversionRate == nil || *got.ConversionRate != 1 ||
      got.MatchedGrossRevenue == nil || got.MatchedGrossRevenue.AmountMinor != 5000 {
      t.Fatalf("returning customer's post-lead receipts: %+v, %v", got, err)
  }
  ```
- [ ] Add historical version-one fixture coverage: `Get` returns null metrics and `report_definition_changed`; failed refresh preserves the historical snapshot; successful refresh produces the new totals and retains an older-than-90-days cohort and saved spend coverage. Setup may load a historical DB fixture; verification must use `Get`, not direct SQL or private fields.
- [ ] Run `go test ./internal/integration -run '^TestMetaReporting' -count=1 -timeout=5m`; verify the new behavior fails before implementation.
- [ ] Remove prior-payment disqualification in matching; keep prior payments excluded from revenue. Preserve uncertain timing and identity conflict rules. Publish checkpoint version 2. Use `HasCheckpoint()` for chronology checks, incremental Square inputs, and coverage-window continuity; use `HasComplete()` for freshness/read publication. Do not erase old evidence or extend coverage over gaps.
- [ ] Update read-side reasons per the HTTP contract. Keep existing default three-completed-month behavior and stale last-good results for failed version-two refreshes.
- [ ] Rerun the focused command and `go test ./internal/service ./internal/store`; require passing results. Commit only reviewed task changes as `feat: include returning customers in lead reports`.

## Task 2: Expose saved automatic reports through the production dashboard API

**Files:** Modify `internal/handler/dashboard.go`, `internal/app/app.go`, `internal/httpapi/router.go`; create `internal/handler/dashboard_response.go`, `internal/integration/dashboard_test.go`, and `internal/app/dashboard_test.go`; update `internal/httpapi/errors.go` only for required range handling.

**Interfaces:** Implement the Dashboard HTTP contract above using `LeadReportService.Get`. `handler.Dashboard.Get(echo.Context) error` and `app.Serve(ctx, config.Serve, *slog.Logger) error` remain the public request/startup interfaces. `Serve` always registers the read endpoint, even when provider configuration is absent; then the endpoint reports unavailable data rather than 404.

- [ ] Add HTTP tests for populated/empty/unavailable/stale/mixed-currency results, paired range validation, no-store, JSON field names/nulls, and cross-tenant isolation. Assert explicit out-of-coverage ranges are not silently clipped. With provider network disabled after a successful refresh, report reads must still return saved values.
- [ ] Add a startup test that runs actual `app.Serve` against the test database and clock/network boundary fixtures, authenticates a request, and observes a dashboard 200 response. Do not substitute a hand-built test router for the production-wiring assertion or mock internal services.
- [ ] Run `go test ./internal/integration -run '^TestDashboard' -count=1 -timeout=2m` and `go test ./internal/app -run Dashboard -count=1`; verify the absent route/wrong upload service causes failure.
- [ ] Implement the explicit DTO and adapter; wire `handler.NewDashboard(service.NewLeadReportService(store.NewReportingStore(pool), nil))` into production protected routes. Remove the dead `Application.providerCredentials` / `Dependencies.ProviderCredentials` fields and copies, retaining the used local service.
- [ ] Rerun tests plus `go test ./internal/httpapi ./internal/app`; require passing results. Commit reviewed changes as `feat: serve automatic reporting dashboard`.

## Task 3: Retire Square delivery behavior while retaining reporting connections

**Files:** Modify `internal/service/square.go`, `square_oauth.go`, `connections.go`, `internal/background/square.go`, `internal/handler/meta_connection.go`, `internal/app/app.go`, `internal/store/square.go`, `square_connections.sql.go` via queries; delete `internal/service/square_payments.go`, `internal/store/square_payments.go`, `db/queries/square_payments.sql` and its generated query file after references are removed. Update `internal/integration/connections_test.go`, `square_oauth_test.go`, `square_reporting_test.go`, shared `square_test.go`, and add `square_maintenance_test.go`.

**Interfaces:** Add `func (*SquareService) MaintainConnections(context.Context) error` and `MaintainConnection(context.Context, uuid.UUID) error`. Retain OAuth, `CollectReporting`, `squareServiceError`, credential sessions, and provider clients used by reporting. Rename the supervisor entry to `background.RunSquareMaintenance` with the existing context/service/logger/ticks arguments. Implement the Connections HTTP contract above.

- [ ] Write boundary-driven tests proving startup/hourly maintenance removes expired OAuth attempts, renews six-day-old credentials, retains the merchant name, handles revocation as reauthorization, and never requests payment pages. A subsequent `CollectReporting` must still fetch payment/customer evidence with the renewed credentials. Prove connections survive reconnect/restart without tracking state.
- [ ] Run `go test ./internal/integration -run '^(TestSquareMaintenance|TestConnections|TestSquareReporting)' -count=1 -timeout=3m`; require the new maintenance tests to fail before implementation.
- [ ] Replace legacy payment polling with maintenance: iterate connected tenants, use existing tenant/session locking and `access` renewal, refresh merchant name, and keep OAuth attempt cleanup. Remove `SyncAll`, `SyncTenant`, assessment/polling, `ActivateTracking`, `PreparePayment`, `PrepareTestPayment`, and diagnostic payment-list APIs. Remove now-unused store/query methods; preserve shared error translation and connection primitives. Do not remove provider methods still used by automatic reporting or its validation tooling.
- [ ] Simplify connection responses and selection response DTOs. Preserve the internal Meta dataset/system-user/Page-grant flow; expose reporting setup terminology. Replace legacy sync freshness with report freshness in the UI contract, not invented timestamps.
- [ ] Remove delivery-only test cases/files (`square_sync_test.go`, `square_payments_test.go`) after migrating any credential/revocation tests to retained OAuth/maintenance tests. Update references in `meta_reporting_test.go` and `meta_reporting_migrations_test.go`: replace legacy `SyncTenant` fixture setup with historical payment fixture data, then verify preservation through `LeadReportService.Get`. Rewrite surviving reporting tests to read report/connection public interfaces rather than removed diagnostics. Keep migration tests and the shared Square HTTP fixture.
- [ ] Regenerate with `make generate`; run the focused tests, Meta connection/authorization tests, `go test ./internal/app ./internal/httpapi`, and `make generate-check`. Commit as `refactor: retain Square reporting and connection maintenance`.

## Task 4: Rebuild the frontend in the landing-page theme

**Files:** Modify `web/src/App.tsx`, `components/ProtectedShell.tsx`, `DateRangeControl.tsx`, `RequestError.tsx`, `pages/DashboardPage.tsx`, `ConnectionsPage.tsx`, `LandingPage.tsx`, `auth/AuthenticationGate.tsx`, `styles.css`, `api/DashboardApi.ts`, `dashboardSchemas.ts`, `connectionSchemas.ts`, relevant tests, `web/mocks/{api.ts,fixtures.ts,api.test.ts,vitePlugin.ts}`. Create `components/LeadConversionSummary.tsx` and `RevenueSpendSummary.tsx` only to keep the two reporting sections focused. Record confirmed product/theme facts in `PRODUCT.md` and `DESIGN.md` using the applicable design skill.

**Interfaces:** `makeDashboardApi(fetcher?: Fetch).get(range: DateRange | null, token: string, signal?: AbortSignal)` calls `/api/v1/dashboard` without a query when range is null. Effect schemas match the contracts above. Keep existing `useApiRequest`, auth access, navigation, and request cancellation. The server determines default/actual dates; the browser must not replace the default with its historical last-30-days choice.

- [ ] Add API decoding tests for available/unavailable unions, null dates/timezone, safe nonnegative integer counts/money, finite rate in [0,1], and malformed responses. Add UI tests asserting the two answers, new/returning wording, selected lead dates, payment cutoff, and independent partial-data states. Delayed response A must not replace response B after a range change.
- [ ] Add route tests: normal sign-in reaches `/app`; `/connections` handles selection/reconnect; `/data` and `/payment-issues` replace-navigate to `/app` without fetching retired APIs. Landing waitlist success/error behavior persists. Landing copy must say connect Meta/Square, not upload or exclusively new customers.
- [ ] Run `npm --prefix web test -- src/api/DashboardApi.test.ts src/pages/DashboardPage.test.tsx src/App.test.tsx src/Website.test.tsx`; confirm new contract/behavior failures.
- [ ] Implement the two-section dashboard, server-driven default range, local validation for explicit dates, current/stale/unavailable/error/loading states, and Connections actions. Display gross revenue and spend side by side with no profit/causal/Meta-attribution claims. Use currency-aware formatting and explicit zero versus unavailable values.
- [ ] Apply landing tokens/typography/background/panel treatment throughout the authenticated shell, setup, date controls, authentication/error states. Preserve the landing layout, mark, waitlist, and example-data label; correct its product copy. Use readable mobile stacking, semantic headings, focus visibility, and status announcements. Read the design craft-floor before UI edits; no new visual-world exploration is needed because the user chose the incumbent landing theme.
- [ ] Delete `PaymentIssuesPage.tsx` and its tests, `MetaPerformanceCard.tsx`, `SquareCoverageCard.tsx`, `AuthorizeButton.tsx`, `api/PaymentIssuesApi.ts`, `paymentIssueSchemas.ts`, and retired API tests. Remove unused `formatDate` and `last30Days` only after switching their callers. Keep reusable date validation/formatting needed by the dashboard.
- [ ] Rewrite explicit development mocks for new/returning conversion, gross revenue, stale/empty/disconnected/partial states using the new contract. Remove payment-issue/ROAS/upload responses. Restrict reporting-only mock interception to the new dashboard endpoint; production must not load fixtures.
- [ ] Run frontend tests, typecheck, lint, and production build. Run `npm --prefix web run verify:mock-boundary`. Commit as `feat: rebuild reporting dashboard in the landing theme`.

## Task 5: Remove the upload subsystem and stale product contracts

**Files:** Delete `internal/background/report_uploads.go`, `internal/handler/{report_imports.go,reporting_sources.go}`, `internal/service/{report_imports.go,meta_export_parser.go,meta_export_parser_test.go,uploaded_reporting.go,reporting_sources.go}`, `internal/store/{report_imports.go,uploaded_reporting.go}`, `db/queries/report_imports.sql` and its generated query file. Remove upload-only types/methods from `internal/service/lead_report.go`. Modify router/errors and generation inputs as needed. Delete `web/src/components/{ReportUploadPanel.tsx,ReportUploadPanel.test.tsx,ExportInstructions.tsx}`, `web/src/api/{ReportingApi.ts,ReportingApi.test.ts,reportingSchemas.ts}`, upload behavioral integration tests and upload CSV fixtures.

**Interfaces:** Retained automatic reporting interfaces from Tasks 1–3 remain unchanged. `ProtectedRoutes` contains identity, provider connections, and Dashboard only; all `/api/v1/reporting/imports*` and `/api/v1/reporting/sources` paths return the standard 404.

- [ ] Add/retain HTTP regression assertions for retired API 404s and retained dashboard/connections/waitlist/privacy routes. Preserve automatic-report publication across the existing `reporting_accounts` schema introduced by migration 000008.
- [ ] Remove upload route registrations, error mappings, services/store queries, parser, frontend dependencies, and development fixtures. Preserve shared automatic types/helpers in `lead_report.go`, `lead_matching.go`, and `meta_reporting.go`. Existing source files can be deleted only after their retained callers are moved; do not replace removed behavior with dead compatibility stubs.
- [ ] Delete `internal/integration/{report_uploads_test.go,report_uploads_recovery_test.go,uploaded_reporting_test.go}` and `internal/integration/testdata/report_uploads/` after checking no retained test uses the files. Adapt `report_uploads_migrations_test.go` before removing its fixtures: replace `newUploadFixture`/CSV ingestion with minimal historical SQL fixture setup; test rollback refusal at the migration boundary, and verify retained automatic reports through `LeadReportService.Get` rather than removed `ReportingReadService.Sources`. Preserve all numbered SQL migrations, including the pre-existing untracked 000010 files; historical migrations remain supported. Retain automatic writes using `reporting_account_id` and related schema constraints.
- [ ] Run `make generate`, `make generate-check`, focused route/migration/automatic-report tests, and frontend tests. Search active source/mocks for retired routes, parser types, upload constructors, and deleted imports. Historical migrations/generated schema declarations are allowed matches. Commit as `refactor: remove retired upload reporting paths`.

## Task 6: Align documentation, then verify the complete product

**Files:** Rewrite `README.md`, `docs/mvp.md`, `docs/api.md`, `docs/projects.md`, `docs/validation.md`; update `internal/handler/privacy.html` and relevant policy tests if its description conflicts with storage. Remove superseded `docs/pipeline/*/implementation-plan.md` and `docs/foundation/implementation-plan.md` after consolidating retained operational instructions. Keep the current approved spec/plan and current technical docs.

**Interfaces:** Document exact HTTP contracts above, actual runtime commands/configuration, reporting Page permissions, encrypted evidence retention, gross/cohort definitions, new and returning customers, null/zero semantics, deployment limitations, and provider reconciliation.

- [ ] Consolidate retained setup/deployment/test/credential/tenant-isolation guidance into current docs before deleting old plans. Preserve automatic-report validation and development test mode as tooling, not a second product. Repair broken references such as missing foundation API pages. Document the committed Clerk refresh policy and timeout-investigation limitation without claiming an unverified exploit.
- [ ] Update privacy/product descriptions to reflect retained customer identifiers/encrypted evidence and automatic collection. Do not invent a deletion/retention guarantee or imply dropped historical data. Remove obsolete upload/CAPI optimization promises and new-customers-only reporting claims.
- [ ] Run all required repository checks: `make generate-check`, `make format-check`, `make lint`, `make railway-check`, `make typecheck`, `make test`, `make build VITE_CLERK_PUBLISHABLE_KEY=pk_test_mithril_verification`, `make docker-build VITE_CLERK_PUBLISHABLE_KEY=pk_test_mithril_verification`, and `npm --prefix web run verify:mock-boundary`. Run auth race tests once on the final branch. Use a disposable shared test PostgreSQL via `TEST_DATABASE_URL` where available, as CI does, to avoid repeated container startup. Report any failed command/output and unresolved environment blocker.
- [ ] Inspect desktop and mobile together in the required testing browser; save screenshots of landing, populated dashboard, unavailable/stale state, and Connections. Compare theme, keyboard flow, layout, date changes, and errors. Use only the ChatGPT in-app browser in that app or the dedicated Chrome DevTools testing profile in CLI. Fix observed defects in one batch, then one confirmation pass. Run the design detector once over changed UI targets.
- [ ] Check docs links and retired terminology against source; review the final diff for migration/data changes and unrelated work. Commit reviewed documentation and final verified fixes as `docs: align Flywheel with automatic lead reporting`.

## Execution handoff

The plan is written for sequential execution because reporting types, connection responses, fixtures, and frontend consumers change together. Recommended method: native execution in this session, with one independent whole-change review at the end. The user explicitly requested a separate agent for the already-completed cache fix; that does not automatically choose subagent execution for this plan.

After the user reviews this plan and selects the execution method, use the required execution/workspace skills, track each task, and preserve the full current working snapshot. No product implementation changes were made while writing this plan.
