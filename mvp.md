# MVP: Square-to-Meta Revenue Attribution

## Summary

Build a single-business prototype for Kevin Davis at Pineapple Carpet Cleaning that sends completed Square payments to Meta through the Conversions API and reports Meta-attributed revenue against Meta ad spend.

The MVP lets Meta perform the attribution. It does not independently connect individual Meta leads to individual Square customers or payments.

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

If most Square payments contain a customer with a usable email address or phone number, Meta can match the server-side purchase events and provide sufficiently accurate campaign-level attribution without importing Meta leads into the prototype.

## User

The MVP supports one business:

- Business: Pineapple Carpet Cleaning
- User: Kevin Davis
- CRM and payment system: Square
- Advertising platform: Meta

It does not include generalized onboarding or multi-tenant account management.

## Architecture

```text
Square payment/refund webhook
             |
             v
     Webhook event log
             |
             v
  Fetch payment and customer
       |              |
       |              +----> Unmatched payment
       v
 Build Meta Purchase event
             |
             v
   Meta Conversions API
             |
             v
  Delivery status and errors

Meta Insights API ----> Daily campaign/ad metrics
             |
             v
          Dashboard
```

## Functional requirements

### 1. Connect Square

- Connect Kevin's Square account using OAuth.
- Request only the read permissions required for customers, payments, and refunds.
- Subscribe to payment and refund webhook events.
- Validate every Square webhook signature.
- Deduplicate deliveries using Square's webhook `event_id`.
- Acknowledge valid webhooks quickly and process them asynchronously.

### 2. Process completed payments

- Handle both payment creation and update notifications so a payment first observed in `COMPLETED` status is not missed.
- Ignore payments that are pending, approved, canceled, or failed.
- Retrieve the canonical Payment object from Square before processing it.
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

Square can add `customer_id` asynchronously, so a payment without a customer must be retried for a bounded period before it is classified as unmatched.

### 3. Send purchases to Meta

- Send one Conversions API Purchase event for each eligible completed Square payment.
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

### 4. Process refunds

- Listen for completed Square refunds.
- Associate each refund with its original Square payment when possible.
- Subtract completed refunds from the local Square net-payment total.
- Display gross payments, refunds, and net payments separately.
- Do not assume that recording a refund locally reverses Meta's previously attributed Purchase event.

### 5. Retrieve Meta reporting metrics

- Connect Kevin's Meta ad account with read access to advertising insights.
- Query Insights at least once daily.
- Retrieve campaign- and ad-level metrics for the selected date range, including:
  - spend;
  - impressions;
  - clicks;
  - Meta-attributed Purchase count;
  - Meta-attributed Purchase value.
- Persist daily results so changes and restatements can be inspected.
- Re-query a rolling recent window because attributed conversions can arrive after the advertising date.
- Use the ad account's currency consistently throughout the dashboard.

### 6. Dashboard

The dashboard must support a selectable date range and show:

- Meta ad spend.
- Completed Square payments sent to Meta.
- Gross Square payment value sent to Meta.
- Completed Square refunds.
- Net Square payment value after refunds.
- Conversions API events accepted by Meta.
- Conversions API events failed or awaiting retry.
- Meta-attributed Purchase count.
- Meta-attributed Purchase value.
- Meta-reported ROAS:

  `Meta-attributed Purchase value / Meta ad spend`

- Count and value of unmatched Square payments.
- Campaign and ad breakdowns for spend, attributed purchases, attributed value, and ROAS.

The dashboard must label Square totals and Meta-attributed totals separately. They are not expected to be equal.

## Metric definitions

### Gross Square payment value sent

The sum of `amount_money` for completed Square payments whose Purchase event was submitted to Meta. For the MVP, this is gross receipt value and can include taxes or tips present in the Square payment amount.

### Net Square payment value

Gross Square payment value sent minus associated completed refunds recorded by the prototype.

### Meta event accepted

Meta's Conversions API accepted the event payload. This does not mean Meta matched the customer or attributed the purchase to an advertisement.

### Meta-attributed Purchase value

The Purchase conversion value returned by Meta Insights under Kevin's configured attribution settings.

### Unmatched Square payment

A completed Square payment that could not be sent to Meta because it had no associated customer or the customer had neither a usable email address nor a usable phone number.

### Lead-level reporting

Reporting that shows each individual Meta lead, the campaign or ad that generated it, and its later Square booking or payment outcome. This requires retaining an identifier from the original lead interaction and is explicitly outside this MVP.

## Out of scope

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
- Verify Square webhook signatures using the raw request body.
- Retain the minimum customer data required for delivery and troubleshooting.
- Prefer storing hashes or redacted values instead of raw contact information.
- Never display full customer contact information in logs.
- Send customer information to Meta only in the normalized and hashed form required by the Conversions API.
- Document the data flow and confirm that Kevin's customer disclosures and consent cover the intended use.

## Reliability requirements

- Webhook processing must be idempotent.
- Conversions API delivery must be retryable without creating duplicate events.
- Every completed payment must end in a visible processing state.
- Failed events must retain an actionable error message.
- A reconciliation job must detect completed Square payments missed by webhook delivery.
- A separate reconciliation job must detect stale payments still waiting for customer linkage.

## Pilot plan

### Phase 1: Data-quality audit

- Inspect a representative sample of Kevin's recent completed Square payments.
- Measure the percentage with a `customer_id`.
- Measure the percentage whose customer has a usable email or phone.
- Confirm how taxes, tips, invoices, cash payments, and refunds appear.
- Confirm Kevin's Meta dataset, ad account, currency, and attribution settings.

### Phase 2: Controlled integration test

- Process Square sandbox or controlled live payments.
- Send Meta test events first.
- Verify signature validation, idempotency, identifier hashing, values, timestamps, and retry behavior.
- Confirm that the events appear in Meta Events Manager.

### Phase 3: Live pilot

- Enable live Purchase delivery.
- Run prospectively for at least one normal sales cycle.
- Compare Square events submitted with Meta Insights results.
- Review unmatched payments with Kevin to determine whether his Square workflow needs adjustment.

## Success criteria

The MVP succeeds when:

- Every completed Square payment is classified as sent, waiting, unmatched, failed, or ignored.
- Duplicate Square webhooks do not create duplicate Meta Purchase events.
- All temporary delivery failures are retried and visible.
- Dashboard Square totals reconcile with the prototype's processed payment records.
- Meta spend and attributed values reconcile with Ads Manager for the same date range and attribution settings.
- Kevin can use the dashboard without manually combining Square and Meta data.
- The pilot establishes whether Meta-attributed ROAS is trustworthy enough for Kevin's advertising decision.

As an initial go/no-go threshold, at least 80% of completed payment value should be eligible for CAPI delivery. If coverage is materially lower, the next step is to improve Square customer linkage or add capture of original Meta lead or website identifiers.

## Known limitations

- Meta can accept a CAPI event without matching or attributing it.
- Meta provides aggregated attribution metrics; the MVP cannot explain which specific Square payment was credited to which ad.
- Square payments without an associated customer cannot be matched from payment data alone.
- Hashed email and phone are weaker matching signals than an original Meta Lead ID or browser/click identifiers.
- Payment-only reporting does not show future booked work or cancellations.
- Meta's attribution model and configured attribution window can produce totals that differ from Square's totals.
- Gross payment value can include taxes and tips in the MVP.
- Local refund accounting does not necessarily revise Meta's attributed Purchase value.
- ROAS alone does not determine whether Kevin should hire; that decision also requires margin, technician cost, capacity, and incremental-demand assumptions.

## Triggers for expanding the MVP

Add Meta lead ingestion or website identifier capture only if one or more of these conditions occurs:

- Less than 80% of completed payment value can be sent with usable identifiers.
- Meta attributes too few of the successfully submitted payments to be useful.
- Kevin needs to see which individual leads became customers.
- Kevin needs campaign-level booked-job reporting before customers pay.
- Kevin wants Meta to optimize for qualified leads or booked jobs rather than completed payments alone.
- The difference between Square totals and Meta-attributed totals cannot be explained well enough to support decisions.

## Documentation references

- [Square Customers API](https://developer.squareup.com/docs/customers-api/what-it-does)
- [Square Payments API webhooks](https://developer.squareup.com/docs/payments-api/webhooks)
- [Square webhook overview](https://developer.squareup.com/docs/webhooks/overview)
- [Square webhook signature validation](https://developer.squareup.com/docs/webhooks/step3validate)
- [Meta Business SDK Conversions API](https://github.com/facebook/facebook-nodejs-business-sdk#conversions-api)
- [Meta Marketing API Insights example](https://www.postman.com/meta/facebook-marketing-api/request/zo3xvu7/get-campaign-insights-l3)
