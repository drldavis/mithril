# MVP frontend implementation plan

## Goal and scope

Implement the frontend for Kevin at Pineapple Carpet Cleaning to connect Square/Meta, select Meta assets, and view Meta-attributed results alongside Square payment coverage and read-only payment issues. Follow the approved `docs/api.md` HTTP contract exactly. Backend endpoints may not yet exist; explicitly enabled development HTTP mocks make the UI usable while preserving real Clerk sign-in.

Only frontend code, frontend configuration/documentation, and pipeline tracking change. Do not modify Go, migrations, backend routes, or `docs/api.md`. No disconnect, provider sync/refresh action, tracking activation, delivery retry action, connected-account settings editor, manual attribution, refund/net accounting, campaign breakdown, general delivery log, authentication bypass, or production fixture fallback.

## Main-integration amendment — 2026-10-01

The user requested fetching and merging main before the approved step-2 commit, and applying newly available backend work. Merge `bfda673` incorporates `origin/main` at `3975c3d`. The merged `docs/api.md` supersedes the older Meta asset-selection decisions repeated below:

- Meta adds `delivery_authorization_required`; Square still rejects Meta setup statuses.
- Assets returns only `ad_accounts`; selection sends only `ad_account_id`. The backend creates or reuses the Flywheel Purchases dataset and returns it with the confirmed selection. No dataset picker.
- Automatically submit exactly one available account and show setup progress. Multiple accounts require an explicit choice. Connected accounts never rerun setup. Retry saved delivery authorization without another login, and offer reconnect if access is lost. Keep cancellation, current-session checks, confirmed-success handling, and safe errors.
- Remove the superseded upstream standalone provider components/tests after transferring their contract behaviors into the typed Connections page and visible-behavior tests. Preserve the approved shell.
- `/me` and all connection endpoints now exist; reporting endpoints do not. Add explicit development `reporting-mock` mode that mocks only dashboard/issues, leaving all context and connection calls on the backend proxy. Keep full mock mode for isolated development. Reject production builds of either mock mode and verify passthrough of real connection errors. No component branches or production fallbacks.
- Extend step 2 to include this contract reconciliation, fixture/client tests for the new wire shapes, single-account setup, saved-selection retries, inaccessible-account recovery, connected no-op, and canceled automatic setup. Freeze the reporting test clock so custom-date tests do not depend on today's date.

These amendments come directly from the requested upstream integration; remaining reporting/interface scope and the two planned implementation commits are unchanged. Backend files are merged from main only, with no authored Go, route, or migration changes. Reverify the integrated frontend and run the second cold step-2 review before the already-approved commit, then the whole-feature integration review.

## Existing foundation and approved decisions

### Dashboard viewport and date-picker amendment — 2026-10-01

Latest explicit copy amendment: remove the Meta attribution-window/reporting-basis explanation and the Square payment-date/accepted-events explanation from the dashboard cards. Keep source refresh/sync timestamps and the shared reporting timezone. This supersedes the earlier requirement to display those explanations; API response decoding remains unchanged.

User feedback: the dashboard should fit within the viewport without scrolling, and the date dropdown should be replaced with the always-visible Start date / End date / Apply / Cancel picker shown in the supplied screenshot. Implement these related layout refinements in one follow-up commit (`Fit dashboard and show date picker directly`). Supersede the earlier floating editor and focus-exit cancellation: date fields remain visible, draft edits persist when focus moves away, Apply validates and updates URL/reporting, and Cancel resets drafts/errors to the applied range without hiding fields or reloading data. Remove the preset dropdown, Edit dates button, duplicate date summary, and obsolete prop/state/CSS. Keep the existing default of the last 30 completed days in account/browser timezone and explicit URL date behavior. Use the same date control on payment review; update backend-date-error guidance to refer to date fields.

Use scoped compact desktop spacing/typography, retaining stacked cards and every metric/context/review action. Keep connection and payment-list layouts unchanged. Preserve natural scrolling on narrow/mobile and unusually short or zoomed viewports so content remains accessible; do not clip overflow. Desktop fitting begins at 1000px width, verified at 1024×720, 1280×720, 1366×768, 1440×900, and 1920×1080. Mobile scrolling is the stated working assumption pending optional user clarification.

Verify visible picker/default dates, draft retention, cancel/apply/validation, URL and applied metrics, payment-review date changes, desktop current/stale/unavailable/empty/zero-spend/delivery-attention layouts (including mixed zero-spend+attention), mobile 320/390 wrapping, and keyboard navigation in isolated Playwright. Save screenshots. Adapt existing rendered behavior tests to direct date entry; do not assert component state. Run formatting, lint, typecheck, tests, production build, diff checks, readability review, and a fresh cold review of this user amendment before the follow-up commit checkpoint. No backend/HTTP changes.

The existing app contains `App` -> `AuthenticationGate` -> `ProtectedShell`, real Clerk sign-in and single-organization activation, `/api/v1/me` via Effect with runtime decoding, and local CSS. The current shell only shows tenant name and sign-out. Vitest/Testing Library provide 19 passing baseline tests. Preserve authentication behavior, including sign-out failure recovery and ignoring obsolete session responses.

The approved requirements and interface are local planning evidence at `docs/pipeline/mvp-frontend/requirements.md` and `interface.md`. This tracked plan is self-contained: neither ignored artifact nor the user's temporary image is needed to implement it. The reference look is near-black background, dark bordered cards, off-white/muted text, cyan charts and emphasis, pale-green supporting labels, large ROAS and coverage typography, spacious desktop layout, and stacked mobile controls. Use React, Vite, Effect, Clerk, TypeScript, and local CSS; no UI/chart/router framework is required.

The user approved real Clerk sign-in in mock mode. Mock only application HTTP responses. Production must never activate the mock runtime or replace a failed request with mock data.

## Implementation overview

```text
Real Clerk session -> existing organization/authentication gate
  -> Effect MeApi -> shared HTTP transport -> GET /api/v1/me
  -> protected application shell (tenant name, navigation, sign-out)
     -> Connections page
        -> Effect ConnectionsApi -> authorization / assets / selection / state
        -> authorization URL -> browser navigation -> /connections safe result
     -> Overview + date-range controls
        -> Effect DashboardApi -> inclusive date-range summary
     -> Payment issues page
        -> Effect PaymentIssuesApi -> category/date-range/cursor pages

Shared request execution
  -> fresh Clerk token + operation cancellation/generation
  -> HTTP fetch -> runtime success/error decoding -> typed result
  -> only current operation may update UI, navigate, or report auth failure

Normal dev / production HTTP -> existing proxy or real same-origin backend
Explicit Vite mock mode       -> development middleware -> deterministic fixtures
Rendered tests               -> HTTP boundary double -> same real Effect clients
```

## Contract and architecture decisions

### HTTP operations and decoding

The only application JSON operations are:

| Operation | Request | Response |
| --- | --- | --- |
| Current context | `GET /api/v1/me` | Preserve existing `user.id`, `tenant.id`, `tenant.name` shape. |
| Connections | `GET /api/v1/connections` | `square`, `meta`, and `tracking` as documented. |
| Authorize | `POST /api/v1/connections/{square,meta}/authorize`, JSON `{}` | `authorization_url`; navigate to it without constructing provider parameters. |
| Assets | `GET /api/v1/connections/meta/assets` | `ad_accounts`, `datasets`. |
| Selection | `PUT /api/v1/connections/meta/selection`, JSON `ad_account_id`, `dataset_id` | Confirmed `connected` status and selected account/dataset. |
| Dashboard | `GET /api/v1/dashboard?start_date=...&end_date=...` | `date_range`, `meta`, `square`. |
| Issues | `GET /api/v1/payment-issues?start_date=...&end_date=...&category=...&limit=50[&cursor=...]` | `issues`, nullable `next_cursor`. |

Use Clerk bearer tokens on every operation, JSON content type for writes, and URLSearchParams for queries. Never send tenant IDs. Backend OAuth callbacks and credential exchanges are outside the frontend. Accept only recognized safe provider/result combinations on `/connections`; do not echo arbitrary query content. Every visit/return reloads authoritative connection state.

Create a small shared Effect HTTP function used by all clients, including existing MeApi. It accepts the operation, token, response schema, and cancellation signal. Decode both success and error JSON using Effect Schema. Preserve the existing error tags and add typed distinctions for documented validation, connection-not-ready, asset-unavailable, and provider-unavailable failures. Validate status/code combinations; unknown status/code or malformed JSON/envelopes becomes safe unexpected-response failure. Map network failures to temporary unavailability. A canceled operation is not a visible error.

Schemas mirror the documented fields and allowed enums. Square rejects selection_required; Meta accepts it. Required nullable fields remain required, with null permitted only as specified. Decode finite numeric ratios and safe integer money/count values, real calendar dates, and UTC timestamps; do not apply speculative monetary business constraints not in the contract. Retain snake_case at the API boundary rather than creating a second DTO vocabulary. Extra JSON properties must not be rendered or logged. Provider status does not override independent sync/reporting status.

For dashboard unavailable sections, money, ratio, count, and freshness fields are nullable as documented. Attribution-setting and reporting-basis strings remain context, not invented enum lists. Null never becomes zero. Do not compute reported totals or ROAS from issue rows; only chart presentation widths and currency formatting are derived in the browser.

### Authentication, request lifetime, and navigation

Keep AuthenticationGate responsible for authentication/context. Replace its direct hard-coded business-shell dependency with a render callback for authenticated content, supplying context, sign-out, and a scoped auth-failure callback. The application composition wires actual clients and the protected shell. The gate still owns sign-out/forbidden state transitions; no screen implements a second sign-in workflow.

Use a small shared request hook for fresh-token acquisition, Effect execution, pending/error state, abort on invalidation, and ignoring obsolete results. Reads are keyed by identity and operation inputs; mutations have their own pending state. Validate currentness after token acquisition and after response completion, before **all** side effects including auth-failure callbacks and external navigation. Invalidate on unmount, identity change, newer request, and relevant date/category change. Preserve the gate's existing sign-out recovery. Do not capture a single token for the application lifetime.

Use native browser history for the three frontend paths: `/` (Overview), `/connections`, and `/payment-issues`. These are frontend paths, not new HTTP API endpoints. Use real anchors with same-origin in-app interception, handle popstate, and allow standard modified-click behavior. Store the applied date pair and issue category in URL query parameters; preserve the applied range in navigation links. Do not add dates or credentials to backend OAuth callback requirements. Unknown paths show a simple safe navigation back to Overview. Route changes focus the page heading; payment-review return restores the originating review link when available. Avoid introducing a general routing abstraction.

### Dates, money, and reporting truth

Default to the last 30 completed calendar days ending yesterday. Before initializing this default, resolve the connection read sufficiently to use `meta.ad_account.timezone` if available; on missing timezone or failed connection read use the browser timezone. Connection failure must not block dashboard reporting. A subsequent connection refresh does not silently replace a user-applied range. Explicit valid URL dates take precedence. Date arithmetic operates on calendar dates, including month/year/DST boundaries, without interpreting `YYYY-MM-DD` as a local midnight timestamp.

The date control offers Last 30 days and Custom range. Custom opens labeled inputs, Apply, and Cancel; edits do not affect the applied range until validation succeeds. Cancel discards edits. Invalid URL dates produce visible validation and no malformed reporting request. API `invalid_date_range` leaves an actionable date error. The backend response's timezone and attribution/date convention are visible. Apply affects all summary values and issue links; a changed range starts fresh pagination.

Use Intl currency formatting with each supplied currency's minor-unit exponent rather than assuming every currency uses two decimal places. Explicit currency labels distinguish different sources/currencies. Display zero normally; null uses an em dash plus an explanation. Never add different currencies or compare them on one monetary chart scale. Format issue completion dates using the reporting timezone carried from the dashboard; on a direct issue entry, resolve the dashboard context for that same range before labeling dates with its timezone. If that context fails, show clearly labeled UTC timestamps instead of claiming a reporting timezone that is not known.

### Development HTTP mocks

Implement fixtures and a Fetch-compatible request dispatcher under `web/mocks/`, outside production `src` imports. A Vite development plugin adapts incoming HTTP requests to the dispatcher before the existing `/api` proxy. Enable only with `npm run dev:mock --prefix web` (`vite --mode mock`); normal dev proxies as before. Refuse a build requested with mode `mock`. Dynamically load the plugin only for the mock development server. Add no mock selection logic to components or production clients.

Mock `/me` and all implemented contract endpoints so no Go endpoint is needed locally. Real Clerk configuration, sign-in, membership handling, and token acquisition still execute. Fixtures are synthetic application data, not an authorization substitute; expose no real data, persist no bearer tokens, and bind the development server to local access. No fake session, automatic sign-in, or new product/login endpoint.

Use a server-only `MITHRIL_MOCK_SCENARIO` environment variable with deterministic named scenarios and a documented restart/reset procedure. Default scenario is populated/current. Additional scenarios cover setup, reauthorization, empty-assets, stale, partial-unavailable, zero-spend, empty, delivery-attention, provider-unavailable, and malformed-response. Add stateful behavior only needed for connect/selection and controlled retry recovery. Return fresh Response bodies per request.

In mock mode, authorize responses return an absolute URL on the local frontend origin with the approved `/connections?provider=...&result=...` redirect shape. The mock dispatcher advances synthetic provider state before returning it, so browser navigation/reload exercises the real frontend return flow without visiting Square or Meta. No mock callback route or extra response field. Selection accepts only listed synthetic IDs and returns the documented conflicts. Query dates are honored deterministically: fixtures use stable relative calendar offsets within the requested range, totals and issue data agree where their definitions require it, pagination is reproducible, and requests outside modeled data can return a documented empty scenario. Tests use independent explicit contract examples as well as fixture scenarios to avoid testing fixtures only against themselves.

Keep Vite runtime and mock files typechecked. Browser build verification must prove no mock scenario marker/runtime is emitted, and normal HTTP errors remain failures. Do not rewrite production configuration to permit a fallback.

## Interface implementation

### Overview

Show persistent business identity, Overview/Connections navigation, and Sign out. The main heading is Overview, with dates and the compact range selector aligned alongside it on desktop.

The Meta card uses the large headline **Meta attributed [currency amount equal to ROAS] in revenue per [one currency unit] spent**, plus numeric ad spend and attributed revenue with comparable horizontal bars. The phrase is source-specific and not a profit claim. A zero-spend or unavailable response replaces the ratio headline with explanatory text. Keep attribution setting, reporting-date basis, timezone, and last refresh visible in supporting text.

The Square card emphasizes coverage percentage and a sent/not-sent bar. Use reported coverage percentage; never label all the remainder unmatched. Show sent value, unmatched count/value and its review action, completed value, and sent count. Explain that accepted events are not necessarily attributed. Use source freshness, not the reference image's unsupported live-sounding Sending successfully badge. Show exactly one delivery-attention warning below the card when the count is positive, with its review link. Zero hides the warning; unavailable data does not claim healthy delivery.

Each card independently displays current/stale/unavailable state. Stale preserves data with its timestamp. Unavailable has no fabricated numeric values and leaves the other source usable. No completed payments shows numeric zeros and explains absent coverage. Loading and request errors are explicit; when applying a new range, hide old metrics rather than relabeling them with new dates. Retry reads API data; it does not trigger provider synchronization.

### Connections

Stack provider cards with status, available merchant/asset details, currency/timezone, and source freshness. Display tracking active/inactive and started time when available. Connect for disconnected, Reconnect for needs-reauthorization. Meta selection_required displays two labeled native selects and Save selection. Require explicit selections; do not silently save the first asset. Empty choice lists explain missing assets and disable save. Pending writes disable duplicate submission. Use confirmed selection response and reload connection state after successful save. If that refresh fails, preserve the confirmed save result and show the read failure separately instead of implying the write failed.

Connection-not-ready prompts reconnect; asset-unavailable offers reloading choices and clears inaccessible selection; invalid-request preserves valid edits with a safe error; provider-unavailable offers retry. Once connected show selected assets read-only. Keep safe OAuth-return messaging separate from authoritative loaded state.

### Payment issues and accessibility

Unmatched and delivery-attention links open a read-only page with a category-specific heading, applied dates, timezone, and Back to dashboard. Show date, formatted amount, and human-readable reasons: no linked customer, no usable email/phone, delivery failed, or delivery outcome unknown. No names, email, phone, raw payload, or payment actions. Load more follows opaque cursors; omit cursor for the first page and stop at null. Disable duplicate pagination; append without replacing prior rows; later-page errors preserve rows and retry that page. A range/category change clears old pages and cursors. Prevent duplicate displayed records on retry.

Use semantic headings, links/buttons, associated labels/errors, visible focus, polite loading/result announcements, and text state descriptions in addition to color. Focus a new page heading and restore review-link focus on return. Load more does not steal focus. At 320px and typical mobile widths, stack controls/metrics and wrap safe payment details without horizontal page overflow. No decorative ellipsis menus.

## Ordered implementation steps

There are **two commits**. Step 1 is a complete provider-setup vertical slice with authentication/transport/mock groundwork. Step 2 adds reporting and read-only review on that stable boundary. This separates OAuth/selection failure behavior from date/reporting/pagination behavior for focused verification and rollback; neither commit relies on uncommitted future code. A whole-feature cold integration review is required after both commits.

### Step 1 — Provider connections and development HTTP boundary

**Outcome:** Real Clerk users can open Connections, authorize/reconnect through returned URLs, choose Meta assets, and recover from documented failures. The flow works against real HTTP or explicitly enabled Vite mock HTTP. The existing root shell remains usable with a Connections link; Overview content is implemented only in step 2.

**Depends on:** None.

**Files — modify:**

- `.gitignore` (already changed during planning: ignore pipeline Markdown except implementation plans)
- `docs/pipeline/mvp-frontend/implementation-plan.md` (track this self-contained plan)
- `README.md` (frontend mock setup, real Clerk prerequisite, verification)
- `web/package.json` (dev:mock and mock-build verification scripts)
- `web/vite.config.ts`
- `web/tsconfig.app.json`, `web/tsconfig.node.json` (include only needed mock/test configuration dependencies)
- `web/src/App.tsx`, `web/src/App.test.tsx`
- `web/src/auth/AuthenticationGate.tsx`, `web/src/auth/ClerkApplication.test.tsx`
- `web/src/api/ApiError.ts`, `web/src/api/MeApi.ts`
- `web/src/components/ProtectedShell.tsx`, `web/src/styles.css`

**Files — create:**

- `web/src/api/http.ts`
- `web/src/api/connectionSchemas.ts`, `web/src/api/ConnectionsApi.ts`, `web/src/api/ConnectionsApi.test.ts`
- `web/src/hooks/useApiRequest.ts`
- `web/src/navigation.ts`
- `web/src/pages/ConnectionsPage.tsx`, `web/src/pages/ConnectionsPage.test.tsx`
- `web/src/components/RequestError.tsx`
- `web/src/format.ts` (currency/timestamp presentation shared with step 2)
- `web/src/test/http.ts` (fresh responses, deferred HTTP, and boundary-only test helpers)
- `web/mocks/fixtures.ts`, `web/mocks/api.ts`, `web/mocks/vitePlugin.ts`, `web/mocks/api.test.ts`
- `web/scripts/verify-mock-boundary.mjs`

**Changes:**

1. Establish the shared Effect transport/error mapping and connection schemas/client. Refactor MeApi through that transport without changing `/me` or authentication semantics. Keep Fetch type compatibility for existing consumers.
2. Decouple the authenticated-content render boundary, wire the actual clients/request hook, and introduce protected navigation and the Connections page. Preserve operation lifetime checks before callbacks/navigation. No network calls before Clerk and organization readiness.
3. Implement all connection, authorization-return, asset-selection, tracking, null-detail, freshness, action-pending, and recovery behavior described above. Use the supplied URL unchanged for external navigation; the browser navigation function is the test boundary.
4. Apply the approved dark local-CSS shell and provider-card design. Preserve readable existing authentication/loading/error screens. Do not implement dashboard or payment-issue clients/screens yet.
5. Add explicit local Vite mock mode for `/me` and provider endpoints with setup/current/reauthorization/empty-assets/failure scenarios. Keep all fixture imports out of the production component/client graph; retain real Clerk. Document local synthetic data and restarting scenarios. Later scenarios are added in step 2.
6. Implement production isolation verification: ordinary production build succeeds, mock-mode build is rejected, emitted assets omit a distinctive mock-only marker, and an ordinary dev server aimed at a failing local backend returns a failure rather than fixtures. Run servers on loopback temporary ports and clean up in finally blocks.
7. Update existing tests to route HTTP responses by endpoint and return fresh response bodies. Remove brittle total-request counts that assumed `/me` was the only possible read, while preserving assertions that prohibited protected requests never occur and obsolete identities cannot affect current UI.

**Tests, added with this step:**

- Preserve all existing auth behaviors. Add a connection read or mutation resolving with an obsolete 401 after identity change/sign-out/navigation and prove no newer session is signed out. Obsolete authorization success must not navigate away.
- Render both providers for every legal connection status; cover nullable details, each sync/reporting status, and tracking active/inactive. Square selection_required and malformed required fields fail safely.
- Click Connect/Reconnect for each provider: assert exact path/method/empty JSON/auth header and navigation to the returned URL, with visible pending/duplicate prevention and failure retry.
- Render documented safe callback query combinations; verify connection reload and correct Meta selection-required state. Arbitrary query/error text is not rendered and callback parameters alone do not establish connected state.
- Select both Meta assets and submit: observe connected details and correct body. Cover incomplete selections, empty accounts/datasets, failed choice reads/retry, invalid-request, connection-not-ready, asset-unavailable, provider-unavailable, and successful save followed by failed connection refresh.
- Through public clients, test required success/error decoding, unknown enum/malformed JSON/error envelopes, transport failure, and cancellation. Mock HTTP and browser navigation only, never hooks or clients.
- Exercise the mock dispatcher through its public HTTP request/response boundary for authorization and selection, including conflicts, deterministic reset, and lack of credential echoes. Exercise the Vite mode boundary through the verification script described above.

**Invariants:** All shared architecture/authentication/mock rules above apply. Later dashboard work is unstarted, not missing. No backend change and no mock login. No commit without explicit approval after cold implementation review.

**Verification:**

```text
npm run format:check --prefix web
npm run lint --prefix web
npm run typecheck --prefix web
npm test --prefix web
npm run build --prefix web
npm run verify:mock-boundary --prefix web
git diff --check
```

Also run the step-1 visual checks in the verification section below.

**Commit message:** `Add provider connection frontend with development HTTP mocks`

### Step 2 — Attribution overview and payment review

**Outcome:** The signed-in default page matches the approved visual direction and shows date-filtered Meta results, Square coverage, and read-only categorized/paginated issue review with all required data states.

**Depends on:** Committed and approved step 1.

**Files — modify:**

- `README.md` (remaining scenarios and date/reporting semantics)
- `web/src/App.tsx`, `web/src/App.test.tsx`
- `web/src/components/ProtectedShell.tsx`, `web/src/navigation.ts`, `web/src/styles.css`, `web/src/format.ts`
- `web/mocks/fixtures.ts`, `web/mocks/api.ts`, `web/mocks/api.test.ts`

**Files — create:**

- `web/src/api/dashboardSchemas.ts`, `web/src/api/DashboardApi.ts`, `web/src/api/DashboardApi.test.ts`
- `web/src/api/paymentIssueSchemas.ts`, `web/src/api/PaymentIssuesApi.ts`, `web/src/api/PaymentIssuesApi.test.ts`
- `web/src/dates.ts`
- `web/src/components/DateRangeControl.tsx`
- `web/src/components/MetaPerformanceCard.tsx`, `web/src/components/SquareCoverageCard.tsx`
- `web/src/pages/DashboardPage.tsx`, `web/src/pages/DashboardPage.test.tsx`
- `web/src/pages/PaymentIssuesPage.tsx`, `web/src/pages/PaymentIssuesPage.test.tsx`

**Changes:**

1. Add schemas and Effect clients for dashboard/issues using existing shared transport. Decode source-specific nullability, currencies, dates, status enums, allowed category/reason pairs, and opaque cursor strings without inventing fields.
2. Replace the root placeholder with Overview. Initialize and retain applied dates as specified; add the compact Last 30 days/Custom controls, validation, Apply/Cancel, URL navigation, and report-context presentation.
3. Implement the two metric cards, responsive charts, metric truth/currency handling, all independent data states, and conditional delivery warning. Use backend totals and ratios as authoritative values.
4. Add full-page issue review, category/date query construction, safe reasons, timezone context/fallback, pagination, back navigation, focus restoration, and retained rows on next-page failure. Prevent stale response contamination and duplicate pagination submissions.
5. Extend HTTP fixtures to all dashboard/list scenarios, with reproducible date-sensitive values, correctly related coverage values/counts, multiple cursor pages, and retryable failures. Do not modify components to recognize scenario names.
6. Add contract-derived tests alongside each behavior, complete mock-boundary production verification, and compare desktop/mobile rendered results to the approved visual direction.

**Tests, added with this step:**

- Render the sample contract: spend 240000 USD, attributed revenue 780000 USD, ROAS 3.25; Square sent 795000 of 925000, coverage 85.95, sent count 64, unmatched count 10/value 130000. Assert correct visible values and separate source/context labels, not private chart state. Show no attention warning when count is zero and exactly one linked warning when positive.
- Cover stale Meta/current Square and the reverse; unavailable Meta/usable Square and the reverse; both unavailable; legitimate zeros; no completed payments; zero spend with nonzero attributed revenue; zero revenue with positive spend; source currencies differing and a currency with non-two-decimal minor units. No misleading ROAS, fabricated zero, all-unmatched remainder, or success-health badge.
- Freeze clock at an account/browser timezone boundary and across DST/month/year transitions; assert outgoing default dates correspond to 30 completed calendar days. Account-timezone absence and failed connections still permit dashboard loading using browser fallback. Explicit URL dates remain authoritative.
- Choose Custom, edit, cancel, and apply through controls. Test missing/impossible/reversed dates and backend invalid_date_range; no invalid request on client validation failure. Verify requests and displayed dates/results together. Defer competing HTTP responses to prove old successes and old 401s cannot replace or invalidate current state.
- Follow both review links and observe the same range/category, safe date/amount/reason rows, empty states, and correct paging requests. Load more with opaque encoded cursor; stop on null; retry a failed next page without losing or duplicating rows. Change range/category and prove old cursor/results are not reused.
- Exercise browser back/forward and Back to dashboard through public navigation, retaining dates and appropriate focus. Verify a direct issue URL with dashboard timezone context, and clearly labeled UTC fallback when the context read fails.
- Add public-client malformed-response/error tests for both endpoints, including illegal category/reason combinations and null handling. Existing gate/session and production-isolation tests continue to pass.

**Invariants:** All contract/date/currency/state rules above apply. Payment lists are informational. No production fallback, frontend activation, provider refresh, or manual retry control. Only the supplied API data supports numeric health claims.

**Verification:** Run the same seven commands as step 1, then all remaining visual checks below.

**Commit message:** `Add attribution dashboard and payment issue review`

## Test strategy and traceability

| Requirement | Step | Observable evidence |
| --- | --- | --- |
| FR1-4 authentication, transport, decoding, lifetime | 1; extended in 2 | Existing and new rendered App tests, public client request/response tests, deferred HTTP races. |
| FR5-8 provider flows | 1 | Click/navigation/selection behavior with exact HTTP contract at the external boundary. |
| FR9-14 reporting | 2 | Date interactions and rendered metrics/context/state/warnings against contract examples. |
| FR15-16 payment review | 2 | Links, rows, read-only behavior, pagination/recovery, retained dates. |
| FR17-19 mocks | 1 and 2 | Same app/client graph with HTTP fixtures, real Clerk runtime, Vite mode/build isolation. |
| NFR1-5 stack, usability, behavior tests, checks, scope | Both | Frontend checks, browser visual/keyboard pass, complete diff review. |

Tests exercise rendered application behavior and public API client contracts. No mocking internal collaborators, assertions on hook state, snapshots of implementation trees, or fixture-only assertions that merely mirror the fixture generator. Network, Clerk, clock, browser navigation, and filesystem/process boundaries are permitted doubles. Test currentness through what users see and whether the current identity remains signed in.

## Verification, review, and carried risks

Run the per-step commands once after meaningful changes; fix failures before requesting commit approval. If a full formatter check exposes baseline formatting, restrict corrections to this step's touched frontend files and report unrelated baseline failures rather than silently expanding scope. No Go test/build requirement is introduced by this frontend-only plan.

Use a browser with real Clerk in Vite mock mode to verify: connection authorization return and selection, validation/errors, Overview at desktop and 320/390px mobile widths, all source states, date controls, payment review and Load more, back navigation, sign-out, keyboard focus, visible status text, and absence of horizontal overflow. Use the supplied screenshot if available and the interface description otherwise. The automated tests may substitute the Clerk boundary; the running preview must not.

User amendment during step 1: use the Playwright MCP server with its isolated headless Chromium session for frontend browser verification, save screenshots when visual inspection is needed, and do not connect to or control the user's personal browser/profile/tabs. If Playwright MCP is unavailable, report the blocker without falling back to the personal browser. This amendment supersedes the earlier browser-tool choice; it does not change product scope or commit boundaries.

Real Clerk browser access/configuration may require user action. If an authenticated browser session is unavailable, finish all automated checks, report the exact visual checks blocked, and do not claim they passed or add a bypass. Build uses the configured public Clerk key; never print secret environment values. Vite binding/process restrictions are blockers to resolve or report, not skipped verification. Real Square/Meta/live-backend/pilot acceptance is outside this frontend mock verification.

The root `.gitignore` already has a planning-owned change and the tracked plan will be untracked before step 1. Before implementation, present the exact working-tree status for user disposition as required by plan-build; these files are intended for step 1, not hidden user edits. Record the current HEAD as feature base only when entering implementation. Ignore upstream Markdown artifacts; never force-add them.

After each step, read the complete diff including untracked files, run verification, and immediately launch a fresh cold read-only gpt-6-astra implementation review with exact plan/diff/evidence paths. Fix accepted findings and re-review when warranted (maximum two passes), then request explicit approval for that commit. Do not carry uncommitted step-1 changes into step 2. After the second approved commit, immediately run the required cold whole-feature review against the recorded feature base; fixes require their own verified and approved commit.

## Upstream impact

The interface approval is recorded without requesting another interface checkpoint. Entities/API/data-model/high-level-design stages remain skipped as approved. This plan changes neither requirements nor the approved contract. All final design and failure behavior needed for implementation is repeated here because intermediate pipeline Markdown remains ignored.
