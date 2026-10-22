# Two-question reporting dashboard

Status: design proposed for written-spec review. The user approved the scope in conversation; implementation has not started.

## Purpose and approved decisions

Flywheel answers two questions for a business using Meta lead ads and Square:

1. How many of my leads are turning into paying customers?
2. How much revenue am I generating from those leads compared with my ad spend?

Automatic Meta reporting is the source of leads and spend. Square provides payment and customer evidence. Both new and returning customers count. A person converts once; all qualifying payments after their lead contribute revenue, including deposits, balances, and repeat business. Revenue is gross collected payments, including taxes and tips, without refund subtraction.

The date filter selects when leads arrived. Subsequent payments update that lead cohort even when collected in a later month. Preserve the public landing page and its waitlist. Match the dashboard and connection controls to the landing page's visual theme. Remove unrelated application features and obsolete documentation.

## Approach

Rebuild the authenticated frontend around the existing automatic reporting service and expose its saved results through a real dashboard endpoint. Update matching to include returning customers. Retire the upload and delivery-diagnostic product paths throughout the frontend, backend, tests, and documentation.

This reuses the existing provider collection, encryption, tenant isolation, and saved-report architecture. Restyling the historical dashboard alone would retain the wrong metrics and unavailable API; replacing the reporting engine would unnecessarily discard existing matching and provider safeguards.

## Reporting contract

### Leads and conversion

- Include paid Meta Instant Form leads for the selected ad account; exclude organic and test submissions.
- Continue grouping consistent email/phone evidence into unique people. Names do not establish identity on their own. Keep the existing conservative handling of conflicting identity evidence.
- Preserve the existing cohort rule: each person's earliest known qualifying lead determines their cohort. Repeated submissions do not create another person, conversion, or revenue allocation.
- A person with a provably completed payment after their lead and through the report's payment cutoff counts as converted, regardless of payments before their lead.
- Earlier payments neither contribute revenue nor disqualify the person. Remove the current prior-customer exclusion from the verified denominator and converted numerator.
- Conversion rate is converted people divided by verified lead people. Show a null rate when the denominator is zero.
- Missing contact evidence, identity conflicts, and uncertain timing remain explicitly unverified under the existing conservative matching rules. Do not silently include them in the denominator or treat them as proven non-conversions.
- Display converted count, verified lead count, and percentage together. Show unverified submissions separately with a brief explanation.

### Revenue and spend

- Sum distinct completed Square gross receipts after the person's cohort lead through the report cutoff. Include all subsequent qualifying payments; each receipt is counted once.
- Exclude payments before the lead, payments after the cutoff, and payments whose ordering cannot be established under the existing timing rules.
- Spend covers paid lead-form ads during the selected cohort dates, including qualifying ads with no submissions. Preserve existing classification and coverage checks.
- Present revenue and spend side by side. Do not label their difference as profit or describe matching as proof that advertising caused a purchase. No additional attribution model or Meta-reported purchase value is introduced.
- Preserve integer minor-unit money and explicit currency. Mixed-currency receipts make the revenue comparison unavailable; do not invent exchange rates or hide independently available metrics.
- Explain gross revenue briefly: includes taxes and tips, before refunds. Explain that recent leads can still convert and generate further revenue.

### Dates, availability, and refresh

- Retain the current default: last three completed calendar months in the selected Meta account's timezone, shortened only for the default view when verified source coverage is smaller. Display the actual covered dates.
- Explicit date selections are never silently shortened. Invalid or unsupported ranges produce a clear validation or coverage state.
- Show both lead-period dates and the payment cutoff, with last successful update/freshness information.
- Retain automatic startup/hourly due checks, daily successful-report refresh, and retry on subsequent checks after failure.
- Successful empty periods show zero; incomplete data shows unavailable. Preserve successful results after a failed refresh and label them stale.
- Existing aggregates were computed with prior-customer exclusion. Version or otherwise invalidate those results and recompute from retained evidence before publishing them under the new definition. Until successful recomputation, present an updating/unavailable state rather than relabeling old figures. Old results must remain recoverable if refresh fails.

## User experience and visual design

### Routes

- `/`: existing public landing page and waitlist.
- `/app`: real authenticated dashboard and post-sign-in destination.
- `/connections`: compact Meta/Square setup and reconnection controls.
- `/privacy`: retain the policy required by the existing public/provider flows; ensure its product description is accurate.
- Remove obsolete upload and payment-issue routes and navigation. Known retired authenticated frontend paths redirect to `/app`; removed API routes return the normal not-found response.

### Dashboard

Use the existing Flywheel identity and landing-page design: Inter/system typography, warm light background (`#fdfbf9`), dark text (`#292b2e`), purple primary (`#4f13b0`), soft orange/purple background treatment, translucent panels, and restrained borders. Reuse existing landing tokens and components where practical. Replace the old dark/cyan dashboard styling.

The hierarchy is a small branded header with Connections and sign-out, a lead-period date selector, and two primary reporting sections:

1. **Leads becoming customers:** converted people out of verified leads, conversion percentage, and secondary unverified-submission detail.
2. **Revenue compared with ad spend:** gross revenue collected and Meta lead-ad spend, with the relevant lead period and payment cutoff.

Keep the numbers readable without requiring a chart. Use concise explanatory copy for definitions and freshness. Desktop sections may sit alongside each other; mobile stacks them without horizontal scrolling. Preserve keyboard access, visible focus, properly labeled inputs, readable contrast, and status announcements.

Loading, first sync, disconnected providers, missing permissions, unavailable coverage, stale data, empty periods, and request failures have distinct states. Direct users to Connections when action is required. Display available metrics independently; one unavailable value must not erase the others. No mock values appear in normal application mode.

### Landing page and connections

Preserve the landing page's layout, theme, branding, waitlist, and clearly labeled example data. Update references to uploading Meta data and to exclusively new customers to match automatic connections and new/returning customer reporting.

Connections exposes only authorization, account selection, reconnect actions, and reporting readiness necessary to obtain the two answers. Remove tracking activation, delivery diagnostics, and dataset-management presentation. Preserve shared authorization and credential mechanics needed for reporting, including Page grants. Do not remove a shared provisioning dependency until the reporting path works without it.

## Backend and API

Wire `GET /api/v1/dashboard` to the automatic `LeadReportService.Get` path, replacing the unused upload-backed dashboard handler. The endpoint accepts optional paired `start_date` and `end_date` parameters, derives the tenant exclusively from authenticated context, uses `Cache-Control: no-store`, and returns the standard error envelope.

Use an explicit snake_case response containing requested/actual ranges, timezone, payment cutoff, last successful update, independent metric availability/reasons, verified and converted counts, conversion rate, unverified counts/reasons, spend, revenue, and explanatory notes. Preserve nullability and integer money; serialize a deliberate API contract rather than exposing incidental Go field names. Document the exact JSON contract during implementation planning before coding the client.

Request-time reads aggregate saved results. They do not call providers, decrypt contacts, or rerun matching. Preserve tenant/scope isolation, credential encryption, provider pagination, atomic publication, and currency checks.

Simplify the connections API alongside its consumers to remove obsolete tracking/delivery-only fields. Reporting readiness must not depend on a retired payment-diagnostic workflow. Keep token maintenance and any shared collection behavior required by automatic reporting.

## Removal scope and data compatibility

Remove application code, routes, mocks, fixtures, tests, and scripts used solely for:

- CSV/report upload preview, import, tutorials, source management, and uploaded-report workers/read services.
- Payment-issue and delivery-attention screens, historical Meta purchase/ROAS presentation, and unrelated reporting cards.
- Tracking activation and delivery preparation that serve no remaining reporting or connection requirement.
- Unused duplicate components, dead dependency fields, and helpers made obsolete by the rebuild.

Update SQL query sources and regenerate generated Go code when retiring store interfaces; do not hand-edit generated files. Retain tests for behavior that remains, and remove tests only when their product contract is intentionally retired.

Preserve applied migration history, existing records, and working credentials. Source-code cleanup does not authorize dropping stored customer/upload data or rewriting applied migrations. Inert historical schema may remain for compatibility without retaining a runnable upload product. Any necessary schema change uses a forward migration. Preserve unrelated existing local edits and artifacts; do not bulk-delete untracked `output/` or `sites/` directories.

## Accepted review follow-ups

The user added the Clerk signing-key cache fix to this scope on 2026-10-22 and requested a separate implementation agent with fresh context. Implement and verify it independently of the dashboard work:

- Cache Clerk's complete public signing-key set rather than caching only successful individual key lookups.
- Bound refresh frequency so repeated or varying unknown token key IDs cannot cause one provider request per authentication attempt. Bound retries after provider failures as well.
- Coalesce concurrent refreshes, preserve normal signature/claim verification and error classification, and allow legitimate signing-key rotation through bounded refreshes.
- Keep valid cached-key verification responsive during refresh; respect request cancellation without leaving refreshes permanently blocked.
- Verify behavior through the public verifier with clock/network boundary doubles, including unknown IDs, concurrent requests, rotation, provider failures, and cancellation. Run focused tests and the race detector.

Resolve the broken production dashboard destination through the new dashboard API and route tests. Include the unused authorization component, credential dependency fields, and date formatter in rebuild cleanup unless the new frontend uses them.

Investigate the separate HTTP-server timeout concern against Railway's ingress guarantees before deciding whether an application timeout change is necessary. Record the evidence and any remaining deployment uncertainty; it is not yet a confirmed vulnerability or an approved arbitrary timeout policy.

Investigation (2026-10-22): [Railway's networking specifications](https://docs.railway.com/networking/public-networking/specs-and-limits) document a 60-second idle limit for HTTP/1.1 connections between requests, a five-minute body-upload limit, and request duration/inactivity limits. They do not specify an origin-server header-read deadline or guarantee upstream request buffering. Repository HTTP setup configures shutdown deadlines but no header/read/idle deadlines. Conclusion: public-edge connections are not wholly unbounded, but origin protection is not established by these docs. Keep this as a deployment verification item; do not present it as a demonstrated production exploit. Review an application-level header-read/idle timeout policy during server composition planning if that guarantee cannot be established.

## Documentation

Update README, MVP, API, project overview, provider setup, and validation guidance to describe this single current product. Remove superseded upload/delivery/frontend plans and other documents that prescribe retired product behavior; Git history provides historical recovery. Keep only technical/operational documentation needed to run, secure, test, and understand the retained app.

Correct permission instructions to match reporting authorization. Correct the claim that customer information is never stored: reporting persists customer identifiers and encrypted contact evidence. Update the privacy description as needed to accurately describe actual reporting storage. Remove broken links and stale new-customers-only rules, and ensure the landing copy, dashboard labels, API, and backend use the same definitions.

## Acceptance and verification

Behavioral tests must establish:

1. A new customer and a returning customer each convert once after a qualifying lead; earlier payments do not contribute revenue or exclude either person.
2. Deposits, balances, and later repeat payments contribute once each. Duplicate leads/payments do not inflate counts or revenue.
3. A September lead's November payment updates the September cohort; the comparison uses September spend and the displayed payment cutoff.
4. Identity conflicts, uncertain timing, zero denominators, incomplete coverage, mixed currencies, and failed refreshes produce the specified independent states.
5. Old-definition saved reports are not exposed as new-definition results before recomputation.
6. The production-composed authenticated dashboard endpoint works, tenant isolation holds, and normal sign-in reaches the working dashboard.
7. Frontend date changes, setup/reconnect actions, loading/error/stale/empty states, and removed-route behavior work through public interfaces. Retained landing/waitlist behavior still works.

Run repository generation consistency, formatting, lint, typechecking, backend/frontend tests, production build, Railway checks, mock-boundary checks, and the required Docker build. Verify desktop and mobile in the designated testing browser, save screenshots, and compare the dashboard with the landing page. Use the ChatGPT in-app browser when running in that app; use the dedicated Chrome DevTools testing profile in CLI. Report unavailable prerequisites or sandbox blockers rather than silently substituting a browser or skipping a required check.

Provider network behavior in automated tests uses boundary doubles; tests do not mock internal collaborators or assert private state. Live provider reconciliation remains a separate validation of data accuracy and is not implied by passing local tests.

## Review handoff

After written-spec approval, produce an implementation plan with explicit tasks for reporting semantics/recomputation, API composition, frontend/theme, obsolete-path removal, documentation, and verification. Track the separately authorized Clerk cache implementation and the timeout investigation alongside that plan. Build on the current on-disk work without committing unrelated changes.
