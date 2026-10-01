# MVP: Square-to-Meta Revenue Attribution

## Summary

Build a single-business prototype for Kevin Davis at Pineapple Carpet Cleaning that sends completed Square payments to Meta through the Conversions API and reports Meta-attributed revenue against Meta ad spend.

The MVP lets Meta perform the attribution. It does not independently connect individual Meta leads to individual Square customers or payments.

The primary user outcome is an approximate answer to how much revenue advertising generates, using Meta-attributed Purchase value, ad spend, and ROAS. Square coverage explains the completeness of the input data. Local refund reconciliation and net-payment accounting are deferred beyond the MVP.

## Problem

Kevin cannot tell whether his Facebook advertising generates enough paying work to justify increasing ad spend or hiring another technician. He tried to connect the systems with Zapier, but the setup was too complicated.

## Goal

Give Kevin a simple dashboard that answers:

1. How much did we spend on Meta ads?
2. How much completed Square payment value did we send to Meta?
3. How much revenue did Meta attribute to its ads?
4. What ROAS does Meta report?
5. How many Square payments could not be sent because they lacked usable customer identifiers?

## Core hypothesis

If most Square payments contain a customer with a usable email address or phone number, Meta can match the server-side purchase events and provide sufficiently useful aggregate attribution without importing Meta leads into the prototype.

## User

The MVP supports one business:

- Business: Pineapple Carpet Cleaning
- User: Kevin Davis
- CRM and payment system: Square
- Advertising platform: Meta

Kevin authorizes access himself through the website's Connect Square and Connect Meta flows. We configure the developer applications and integration infrastructure; we do not log in as Kevin or ask for his passwords. Generalized onboarding and multi-tenant account management are out of scope.

## Hosting and access

- Deliver the MVP as a website hosted on Railway.
- Include account connection and reconnection flows for Kevin.
- Choose the website's own login mechanism during application foundation design; connecting a provider account and authenticating access to the website are separate concerns.
- Kevin does not currently send Purchase events to Meta through another integration, as confirmed during planning.

## Architecture

```text
Hourly Square poller
       |
       +----> Payments API (`updated_at` window + cursor pagination)
       |
       v
Minimal payment processing records + persisted checkpoint
       |
       +----> Fetch/recheck customer ----> Unmatched payment
       |
       v
Build Meta Purchase event ----> Meta Conversions API
                                      |
                                      v
                           Delivery status and errors

Meta Insights API ----> Daily account metrics
             |
             v
          Dashboard
```

## Functional requirements

### 1. Connect Square

- Provide a Connect Square button that takes Kevin through Square OAuth to authorize his account.
- Request only the read permissions required for locations, customers, and payments.
- After authorization, poll Square's canonical Payments API hourly across all locations.
- Query by `updated_at` from an overlapped prior checkpoint through a fixed upper bound captured at the start of the run, and follow every pagination cursor for that same bounded window.
- Idempotently upsert processing records by Square payment ID and persist the successful checkpoint after all locations succeed. If a run fails, leave its checkpoint unchanged so the bounded window is safely replayed.

### 2. Process completed payments

- Process both newly created and subsequently updated payments returned by the hourly poll so a payment that later reaches `COMPLETED` status is not missed.
- Ignore payments that are pending, approved, canceled, or failed.
- Treat the Payment returned by Square's canonical Payments API as the source of payment state.
- Use the Square payment ID as the internal payment identifier.
- If the payment has a `customer_id`, retrieve the corresponding customer.
- Normalize the customer's email address and phone number for Meta's required format.
- Do not send a Purchase event unless at least one usable customer identifier is available.
- Classify every completed payment as exactly one of:
  - sent to Meta;
  - waiting for Square customer linkage;
  - unmatched because no usable customer identifier exists;
  - failed and eligible for retry;
  - ignored with an explicit reason.

Square can add `customer_id` asynchronously. Recheck a payment without a customer on a bounded schedule before classifying it as unmatched; the ordinary overlapped `updated_at` poll must also apply any later canonical update idempotently.

Completion-time convention, approved during Square integration design: use Square's card capture timestamp when supplied. Otherwise freeze `updated_at` from the first observed `COMPLETED` response as an estimate. It can be later than actual completion, affecting tracking-start inclusion, reporting dates, and the seven-day customer recheck deadline. Later observations never replace the chosen timestamp.

### 3. Send purchases to Meta

- Send one Conversions API Purchase event for each eligible completed Square payment. A deposit and a final balance are separate events, each containing only the amount paid in that transaction. For example, a $100 deposit followed by a $200 balance produces two events totaling $300, reported at their respective payment completion times. Purchase events represent payments, not unique jobs; grouping payments by job is out of scope.
- Include:
  - event name;
  - payment completion time;
  - stable event ID derived from the Square payment ID;
  - gross payment value;
  - currency;
  - normalized and SHA-256-hashed email and/or phone;
  - the action source appropriate to Kevin's actual Square payment workflow.
- Use the same event ID for every retry so Meta can deduplicate repeated submissions.
- Store the request status, attempt count, Meta response, and last error.
- Retry temporary failures with backoff.
- Do not treat an accepted API response as proof that Meta matched or attributed the event.

The action-source mapping must be verified during implementation after reviewing how Kevin accepts Square payments, such as in person, by invoice, or online.

### 4. Retrieve Meta reporting metrics

- Provide one Connect Meta authorization flow so Kevin grants the access needed for dataset setup, conversion delivery, and advertising insights. Use the user token to find or create the "Flywheel Purchases" dataset in Kevin's Meta business and associate it with the selected ad account. Then use Meta's Business On Behalf Of API and Flywheel's partner admin system user to provision a customer system-user token for ongoing access without another login. The connection is complete only after token provisioning, ad account assignment, and dataset access verification succeed. Do not use datasets with other names or ask Kevin to choose one. Save the dataset ID and reuse it on reconnection and retries; do not create a new dataset each time Kevin signs in.
- Query Insights at least once daily.
- Retrieve account-level metrics for the selected date range, including:
  - spend;
  - Meta-attributed Purchase value.
- Persist daily results so changes and restatements can be inspected.
- Re-query a rolling recent window because attributed conversions can arrive after the advertising date.
- Use the ad account's currency consistently throughout the dashboard.

### 5. Dashboard

The dashboard must support a selectable date range and answer the five questions in the Goal section with:

- Meta ad spend.
- Meta-attributed Purchase value.
- Meta-reported ROAS:

  `Meta-attributed Purchase value / Meta ad spend`

- Gross Square payment value sent to Meta.
- Count and value of unmatched Square payments.

The dashboard must label Square totals and Meta-attributed totals separately. They are not expected to be equal. If payments are awaiting retry or delivery has failed, show a single warning that links to the affected payments; do not reserve dashboard space for operational details when the integration is healthy.

## Proposed dashboard wireframe

The first release uses one overview screen. The values below are illustrative and do not represent Kevin's actual data.

```text
+-----------------------------------------------------------------------+
| PINEAPPLE ATTRIBUTION              Sep 1 - Sep 30 [v]   Updated 8m ago |
+-----------------------------------------------------------------------+
| META-REPORTED RESULTS                                                 |
|                                                                       |
|  Ad spend              Attributed revenue              ROAS           |
|  $2,400                $7,800                           3.25x          |
|                                                                       |
|  Attribution is reported by Meta.                                     |
+-----------------------------------------------------------------------+
| SQUARE DATA COVERAGE                                                  |
|                                                                       |
|  $7,950 of $9,250 payment value sent to Meta (86%)                    |
|  64 payments sent  |  10 unmatched ($1,300)  [Review unmatched]      |
+-----------------------------------------------------------------------+
```

### Wireframe behavior

- The date range controls every value on the screen.
- Square payment totals and Meta-attributed totals remain visually separated so they are not mistaken for the same measurement.
- Payment-value eligibility is calculated as payment value sent to Meta divided by total completed payment value.
- Review unmatched payments opens a read-only list containing payment date, amount, and the reason it could not be sent. The MVP does not provide manual attribution.
- If a delivery needs attention, show one warning below Square data coverage with a link to the affected payments. Hide the warning when there are no delivery issues.
- Campaign filtering, campaign and ad breakdowns, a general delivery log, and a general settings screen are deferred until Kevin demonstrates a need for them. Initial provider connection and reconnection flows are included.

## Metric definitions

### Gross Square payment value sent

The sum of `amount_money` for completed Square payments whose Purchase event was accepted by Meta. An attempted submission, failed request, or unknown delivery outcome does not count as sent. For the MVP, this is gross receipt value and can include taxes or tips present in the Square payment amount.

### Reporting dates

Choose and document a consistent reporting timezone and Meta reporting-date convention during reporting design. Square date ranges use payment completion time, not submission or acceptance time. Show Meta's attribution settings and reporting-date convention alongside the results so the selected date range is interpretable across both sources.

### Meta event accepted

Meta's Conversions API accepted the event payload. This does not mean Meta matched the customer or attributed the purchase to an advertisement.

### Meta-attributed Purchase value

The Purchase conversion value returned by Meta Insights under Kevin's configured attribution settings.

### Unmatched Square payment

A completed Square payment that could not be sent to Meta because it had no associated customer or the customer had neither a usable email address nor a usable phone number.

### Lead-level reporting

Reporting that shows each individual Meta lead, the campaign or ad that generated it, and its later Square booking or payment outcome. This requires retaining an identifier from the original lead interaction and is explicitly outside this MVP.

## Out of scope

- Square refund ingestion, local refund reconciliation, and net-payment accounting.
- Meta Lead Ads webhooks or lead retrieval.
- Importing Meta leads into Square.
- Lead-level or customer-level attribution reporting.
- Square booking or appointment reporting.
- Measuring booked jobs before payment.
- Independent attribution that overrides or audits Meta's attribution model.
- Capturing Meta browser or click identifiers from Kevin's website.
- Phone-call attribution.
- Creating, editing, or optimizing Meta campaigns.
- Sending qualified-lead or booked-job lifecycle events to Meta.
- Other advertising platforms.
- Historical attribution before the prototype activation date.
- A staffing recommendation or automatic decision to hire.

## Security and privacy

- Store Square and Meta access tokens encrypted.
- Retain the minimum customer data required for delivery and troubleshooting.
- Prefer storing hashes or redacted values instead of raw contact information.
- Never display full customer contact information in logs.
- Send customer information to Meta only in the normalized and hashed form required by the Conversions API.
- Document the data flow and confirm that Kevin's customer disclosures and consent cover the intended use.

## Reliability requirements

- Hourly Square polling must use cursor pagination, a fixed run upper bound, an overlap from the previous successful `updated_at` checkpoint, and idempotent upserts.
- Polling checkpoints advance only after the bounded resource window succeeds; a failed or interrupted run must be safe to replay.
- Conversions API delivery must be retryable without creating duplicate events.
- Every completed payment must end in a visible processing state.
- Failed events must retain an actionable error message.
- Customer linkage must be rechecked for a bounded period, after which the payment receives an explicit unmatched outcome unless a later canonical update changes it.

## Pilot plan

Run one prospective live pilot. The pilot itself measures Square data quality, so a separate historical audit is not required.

Before enabling live Purchase delivery, process one controlled payment end to end as a Meta test event. Confirm the correct Square location, Meta dataset and ad account, currency, attribution settings, and `action_source`; verify hourly polling, identifier hashing, the stable event ID derived from the Square payment ID, and duplicate-safe retries; and confirm the event's original payment completion time, value, and currency in Events Manager. Confirm that Kevin's customer disclosure and consent cover the data transfer. This is an activation check, not a separate pilot phase.

Then:

- Enable live Purchase delivery for all eligible completed payments.
- Run prospectively; the pilot duration will be decided later and does not block project planning.
- Measure the percentage of completed payment value sent to Meta and classify unmatched payments as they occur.
- Compare Square events submitted with Meta Insights results.
- Review unmatched payments with Kevin to determine whether his Square workflow needs adjustment.

## Success criteria

The MVP succeeds when:

- Every completed Square payment is classified as sent, waiting, unmatched, failed, or ignored.
- Replayed or overlapping Square poll results do not create duplicate Meta Purchase events.
- All temporary delivery failures are retried and visible.
- Dashboard Square totals reconcile with the prototype's processed payment records.
- Meta spend and attributed values reconcile with Ads Manager for the same date range and attribution settings.
- Kevin can use the dashboard without manually combining Square and Meta data.
- The pilot establishes whether Meta-attributed ROAS is trustworthy enough for Kevin's advertising decision.

Business success thresholds and the pilot evaluation date will be decided later. The previously suggested 80% payment-value coverage threshold is not an agreed requirement and does not gate project planning.

## Known limitations

- Meta can accept a CAPI event without matching or attributing it.
- Meta provides aggregated attribution metrics; the MVP cannot explain which specific Square payment was credited to which ad.
- Square payments without an associated customer cannot be matched from payment data alone.
- Hashed email and phone are weaker matching signals than an original Meta Lead ID or browser/click identifiers.
- Payment-only reporting does not show future booked work or cancellations.
- Meta's attribution model and configured attribution window can produce totals that differ from Square's totals.
- Gross payment value can include taxes and tips in the MVP.
- The MVP does not ingest Square refunds or adjust its payment totals or submitted Purchase events for refunds. Reported returns are not a refund-adjusted measure of profit.
- ROAS alone does not determine whether Kevin should hire; that decision also requires margin, technician cost, capacity, and incremental-demand assumptions.

## Triggers for expanding the MVP

Add Meta lead ingestion or website identifier capture only if one or more of these conditions occurs:

- Payment-value coverage falls below a threshold agreed during pilot evaluation.
- Meta attributes too few of the successfully submitted payments to be useful.
- Kevin needs to see which individual leads became customers.
- Kevin needs campaign-level booked-job reporting before customers pay.
- Kevin wants Meta to optimize for qualified leads or booked jobs rather than completed payments alone.
- The difference between Square totals and Meta-attributed totals cannot be explained well enough to support decisions.

## Deferred enhancement: refund reconciliation

If refund-adjusted accounting becomes useful, poll and record completed refunds, associate each with its original payment, and expose gross payment value, refunded value, and net value separately. Replayed refunds must not be counted twice. Refunds for payments completed before the tracking start remain available for reconciliation but do not reduce pilot totals, since those original payments were excluded.

This enhancement does not imply that recording a refund retracts a Meta Purchase event or revises Meta's attributed revenue. Its reporting-date rules must be designed before implementation. It requires refund polling, a separate refund checkpoint, minimal refund records, and associated tests; none are MVP requirements.

This scope decision supersedes refund-polling expectations in the earlier foundation planning artifacts.

## Documentation references

- [Square Customers API](https://developer.squareup.com/docs/customers-api/what-it-does)
- [Square List payments API](https://developer.squareup.com/reference/square/payments/ListPayments)
- [Square List payment refunds API](https://developer.squareup.com/reference/square/refunds-api/list-payment-refunds)
- [Meta Business SDK Conversions API](https://github.com/facebook/facebook-nodejs-business-sdk#conversions-api)
- [Meta Marketing API Insights example](https://www.postman.com/meta/facebook-marketing-api/request/zo3xvu7/get-campaign-insights-l3)
