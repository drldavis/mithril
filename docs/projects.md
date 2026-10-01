# MVP project breakdown

## Purpose

Divide the [MVP](mvp.md) into manageable projects within one application. These are work packages, not separate services or repositories. The MVP defines product scope; this document defines ownership and sequencing.

Write each project's detailed spec when that project is ready to start, using what earlier work has taught us. Defer database schemas, internal APIs, library choices, retry intervals, and other implementation details until needed. Agree on shared data contracts before dependent implementation begins.

## Projects and dependencies

| Project | Outcome | Depends on |
| --- | --- | --- |
| 1. Application foundation | Kevin can securely access the website on Railway | None |
| 2. Square integration | Completed payments and customer identifiers are reliably available | 1 |
| 3. Meta connection and conversion delivery | Kevin authorizes Meta and eligible payments reach CAPI | 1; 2 for payment delivery |
| 4. Meta reporting | Daily account spend and attributed revenue are available | Meta connection from 3 |
| 5. Dashboard | Kevin can see ROAS, payment coverage, and payments needing attention | 2, 3, 4 |
| 6. Pilot activation | The complete workflow runs against Kevin's accounts | 1–5 |

Start with the application foundation. Square integration and Meta authorization can then progress independently. Prove a Square payment can reach Meta as a test event as soon as those paths meet. Reporting can proceed once Meta authorization works; it does not require waiting for live conversion attribution. Finish the dashboard and activate the pilot after the integrated checks pass.

## Parallel delivery strategy

After the application foundation is complete, the following work can proceed in parallel:

- Build the Square integration.
- Build the Meta connection, ad account selection, and Flywheel dataset setup flow. Within Project 3, treat this as a separate phase from conversion delivery because it does not depend on Square.
- Build Meta reporting after the Meta connection contract is established; it does not depend on conversion delivery.
- Build conversion transformation and CAPI delivery against representative Square payment fixtures once the shared payment contract is established. Connect it to the real Square integration when both are ready.
- Build the dashboard frontend against representative API fixtures once the dashboard contract is established. Connect it to the real backend projections when Projects 2–4 are ready.

Agree on the shared [frontend API contract](api.md) before dependent frontend and backend implementation begins. It defines provider connection flows, Meta ad account selection and dataset setup, dashboard metrics, payment-attention details, state and error values, money and date semantics, and representative success, empty, stale, and failure responses. Keep backend-internal interfaces and provider-specific storage, polling, retry, and API-client details inside their owning projects.

Parallel branches must coordinate migration numbers and keep changes to shared composition files, routing, configuration, the frontend application root, and dependency lockfiles small. Integrate each contract with fixtures before assembling the end-to-end workflow.

## 1. Application foundation

**Outcome:** Kevin can securely access a working website hosted on Railway.

**Scope**

- Establish the application and deployment workflow.
- Provide website authentication and restrict access to Kevin's business data.
- Establish persistence, configuration, and secure storage for provider credentials.
- Provide the foundation for provider callbacks, asynchronous processing, and scheduled work as the integrations require them.

**Acceptance criteria**

- Kevin can sign in and sign out of the deployed website.
- An unauthenticated visitor cannot access business data or authorize integrations for Kevin's account.
- Required application state survives a restart or deployment.
- Credentials are not exposed in browser responses or application logs.

**Decide when starting:** application stack, website login mechanism, persistence, Railway deployment arrangement, and the minimum background-processing support needed by the next projects.

## 2. Square integration

**Outcome:** The application reliably tracks Kevin's completed payments and retrieves their available customer identifiers for Meta delivery.

**Scope**

- Own Connect Square, OAuth credential maintenance, and reconnection.
- Poll Square's canonical Payments API hourly across all locations using `updated_at` windows, cursor pagination, and a fixed upper bound captured at the start of each run.
- Persist one shared payment checkpoint, overlap the previous successful window to tolerate eventual consistency, and idempotently upsert minimal payment processing records. Advance the checkpoint only after all locations succeed.
- Retrieve customer records for payments that have a `customer_id`.
- Identify payments with usable customer identifiers and payments waiting for linkage or remaining unmatched.
- Recheck delayed customer linkage for a bounded period.
- Make payment facts and eligibility reasons available to conversion delivery and the dashboard.

**Acceptance criteria**

- Kevin can authorize his Square account himself and reconnect if needed.
- A payment that becomes completed is captured by the next successful hourly polling cycle, including when its status changed after creation.
- Pagination and overlapping `updated_at` windows do not duplicate payment records.
- Incomplete payments do not become eligible purchases.
- Missing customer linkage is retried and eventually has an explicit outcome.
- A failed or interrupted poll resumes from its persisted checkpoint; the fixed upper bound and overlap prevent gaps while later runs collect newer updates.

**Decide when starting:** initial checkpoint, overlap duration, payment completion timestamp source, identifier eligibility rules, and the payment data needed by project 3. All locations are in scope; missing customer information is rechecked hourly for seven days; Meta owns its normalization and hashing rules.

Refund ingestion and local net-payment accounting are deferred as described in [the MVP's refund reconciliation enhancement](mvp.md#deferred-enhancement-refund-reconciliation).

## 3. Meta connection and conversion delivery

**Outcome:** Kevin authorizes Meta, and eligible Square payments are delivered as Purchase events with a visible delivery result.

**Scope**

- Own Connect Meta, ad account selection, Flywheel dataset lookup or creation and association in Kevin's Meta business, credential maintenance, and reconnection. Reuse a single existing "Flywheel Purchases" dataset by name; never select a dataset with another name.
- Persist the Flywheel dataset ID and reuse it on retries and reconnection so repeated setup does not create another dataset.
- Use a user-token grant for dataset setup and Meta's Business On Behalf Of API to provision a customer system-user token for ongoing CAPI delivery and Insights reporting without a second login. Preserve the dataset and selection if provisioning fails.
- Translate eligible Square payments into Purchase events.
- Normalize and hash identifiers according to the selected integration's requirements.
- Own stable conversion IDs, delivery attempts, retries, and acceptance status.
- Make delivery outcomes available to the dashboard and Meta connection information available to reporting.

**Acceptance criteria**

- Kevin can complete one Meta grant and select the intended ad account when needed. Flywheel finds or creates and connects its "Flywheel Purchases" dataset, then provisions ongoing system-user access without another login. Failed provisioning can be retried without creating another dataset.
- A controlled payment appears in Meta's test events with the expected value, currency, identifiers, and timestamp.
- A $100 deposit and $200 balance produce separate events totaling $300.
- Reprocessing the same payment does not create a second logical conversion; retries retain its event ID.
- Failed or uncertain delivery does not count as sent. Only confirmed Meta acceptance does.
- Temporary delivery failures can recover, and unresolved failures retain an actionable reason.
- No Purchase event is sent for a payment without a usable customer identifier.

**Decide when starting:** current Meta permissions and access requirements, supported dataset creation and ad account association APIs, recovery from partial setup without duplicate datasets, action-source mapping for Kevin's payment methods, delivery retry limits and event-age handling, and the shared payment/delivery contract with project 2.

## 4. Meta reporting

**Outcome:** The application has daily account-level ad spend and Meta-attributed Purchase value for the dashboard.

**Scope**

- Use the Meta connection established in project 3.
- Retrieve and persist account-level Insights metrics at least daily.
- Refresh recent reporting periods to pick up attribution changes.
- Own metric selection, reporting dates, timezone, currency, attribution settings, and freshness information.
- Define the reporting contract consumed by the dashboard, including how Square payment dates are presented alongside Meta reporting dates.

**Acceptance criteria**

- Spend and attributed Purchase value agree with Ads Manager under the same account, date range, and attribution settings.
- Subsequent refreshes update changed values without duplicating totals.
- A failed refresh preserves the last successful results and exposes their age.
- Missing or unavailable data is distinguishable from a reported zero.
- The reporting timezone and date convention are explicit.

**Decide when starting:** exact Insights fields, attribution and reporting-date settings, refresh window, initial reporting range, and behavior when provider data is unavailable or currencies differ.

## 5. Dashboard

**Outcome:** Kevin can answer the MVP's five questions from one page.

**Scope**

- Implement the overview and date selection described in the MVP wireframe.
- Show Meta spend, attributed revenue, and ROAS.
- Show Square payment value accepted by Meta and its coverage of completed payment value.
- Show unmatched payment count and value with a read-only detail list.
- Show a warning and affected-payment details when delivery needs attention.
- Present attribution context and data freshness clearly.

**Acceptance criteria**

- Selecting a date range updates the displayed results according to the reporting contract.
- Square coverage counts accepted payments only; failed and uncertain deliveries are excluded from the sent total.
- Unmatched payment details show date, amount, and reason without exposing full customer contact information.
- Square totals and Meta-attributed revenue are labeled separately.
- Zero ad spend does not produce an invalid or misleading ROAS.
- Loading, empty, stale, and error states are understandable.
- The healthy dashboard does not show operational warnings or a general delivery log.

**Decide when starting:** final layout, date presets, wording, responsive behavior, and presentation of incomplete or stale data. Use the existing wireframe as the starting point.

## 6. Pilot activation

**Outcome:** Kevin's connected website processes new Square payments and displays live Meta reporting.

**Scope**

- Complete the activation check described in the MVP using a controlled payment and Meta test events.
- Verify the selected Square location, Meta ad account and Flywheel dataset, currency, action source, and reporting settings together.
- Confirm the customer disclosure and consent requirement already documented in the MVP.
- Enable live delivery from a defined tracking start time.
- Verify the full experience with Kevin and observe coverage, unmatched payments, and reporting as data arrives.

**Acceptance criteria**

- The controlled payment passes through the deployed integration with the expected Meta test event and local delivery outcome.
- Duplicate delivery and temporary failure recovery work across the integrated workflow.
- Kevin can connect his accounts and use the dashboard without combining data manually.
- Eligible payments after activation are processed and their outcomes are visible.
- Reporting refreshes and displays the latest available Meta results, including a legitimate zero attributed value.

**Decide when starting:** activation date and operational handoff. Pilot duration and business success thresholds can be decided later; they are not prerequisites for dividing or building the work.

## Shared boundaries

- **Square integration owns payment facts and eligibility.** Meta delivery owns whether an eligible payment was accepted. The UI combines these facts; it does not invent a separate processing lifecycle.
- **Meta connection is shared by delivery and reporting.** Project 3 establishes it; project 4 uses it.
- **Meta reporting owns reporting conventions.** The dashboard applies them rather than choosing its own date or attribution rules.
- **Each project includes its own verification and failure handling.** Pilot activation verifies the assembled workflow; it is not where all testing begins.
- **Detailed specs are written as work approaches.** Update dependent projects when evidence changes a boundary, without predesigning the entire application.

## Decisions already settled

- One business, one website hosted on Railway.
- Kevin authorizes Square and Meta himself.
- Flywheel finds or creates one "Flywheel Purchases" dataset in Kevin's Meta business after Meta authorization and ad account selection, then reuses it on reconnection. Kevin does not create or select a dataset.
- One Purchase event per eligible completed payment, including separate deposit and balance events.
- Sent means accepted by Meta; acceptance does not establish attribution.
- Meta performs attribution; reporting is account-level for the MVP.
- Refund ingestion, local reconciliation, and net-payment accounting are deferred beyond the MVP.
- Meta lead ingestion, booking reporting, campaign management, and independent attribution remain out of scope.
- Business success thresholds are deferred.
