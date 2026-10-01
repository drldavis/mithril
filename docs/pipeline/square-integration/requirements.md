# Square integration requirements

## Feature

Connect a tenant's Square merchant account and reliably make its completed payments and customer contact candidates available to Meta delivery and dashboard reporting.

## Goal / non-goals

### Goal

Let Kevin authorize Square once, automatically synchronize every location in the connected merchant account, and retain the minimal payment processing state needed for reliable delivery and coverage reporting. Each completed payment must have an explicit eligibility outcome that downstream Meta delivery can consume without knowing how Square polling works.

The product's main outcome is an approximate view of advertising returns from Meta's attributed revenue and ad spend. Refund reconciliation and net-payment accounting are deferred beyond the MVP.

### Non-goals

The Square integration does not send Meta events, normalize or hash identifiers for Meta, determine Meta delivery outcomes, retrieve bookings or appointments, modify Square data, or import historical payments completed before the tracking start time.

## Requirements

### Connection and location scope

1. An authenticated and authorized tenant user must be able to connect the tenant's Square merchant account through Square OAuth.
2. The authorization request must ask only for the read access required to retrieve merchant locations, payments, and customer profiles and to maintain the connection.
3. A tenant may have one connected Square merchant account in the MVP.
4. The integration must synchronize every location accessible through the connected merchant account. It must not require Kevin to choose locations individually.
5. Locations added to the Square merchant account after connection must be discovered and included automatically. Previously observed locations and their synchronized records must remain identifiable if Square later deactivates a location.
6. The application must display whether Square is connected, when synchronization last succeeded, and whether reconnection is required without exposing credentials or provider error details.
7. The integration must maintain usable OAuth credentials when Square supports refresh. Revoked, expired, or otherwise unusable authorization must stop synchronization, retain previously synchronized data, and place the connection in a visible reconnection-required state.
8. A failed initial authorization must not create a connected Square state. A failed reconnection must not discard still-usable existing credentials or previously synchronized data.

### Tracking start and synchronization

9. Connecting Square must not automatically begin live conversion delivery. The pilot must have an explicit tracking start time, set after the controlled activation test, that establishes when prospective live tracking begins.
10. Payments completed before the tracking start time are outside the live pilot even if Square returns or updates them later. The controlled activation-test payment may be processed separately as a Meta test event. The integration must retain enough reason information to distinguish an out-of-scope payment from a failed or unmatched in-scope payment.
11. The integration must poll Square's canonical Payments API at least hourly.
12. Before polling payments, each synchronization cycle must discover the merchant account's current locations and synchronize every accessible location.
13. Payment polling must use one shared payment checkpoint across all locations. Each poll must use an `updated_at` window beginning at an overlap before its prior successful checkpoint and ending at a fixed upper bound captured for that synchronization cycle.
14. Every page and cursor for every location in the bounded window must be processed. The shared checkpoint must advance only after the complete bounded window has been persisted successfully for every location.
15. If a location or page fails, the successful checkpoint must remain unchanged so the entire bounded window can be replayed without gaps. Successfully stored records may be encountered again during replay and must remain duplicate-safe.
16. Repeated or overlapping results must be idempotently applied using Square's stable payment identifiers.
17. Synchronization for the same tenant and Square connection must not run concurrently in a way that can skip data or advance checkpoints out of order.
18. Temporary Square failures and rate limits must be retryable. An unresolved failure must preserve previously synchronized data and expose that synchronization is stale or needs attention.

### Payments and eligibility

19. The canonical Square Payment object must remain the source of payment status, amount, currency, location, customer linkage, and provider timestamps.
20. Only a payment whose canonical Square status is `COMPLETED` may become eligible for Meta delivery. Pending, approved, canceled, and failed payments must never become eligible purchases.
21. Each completed Square payment represents one logical payment even when it is part of a deposit-and-balance workflow. Separate Square payment IDs must remain separate downstream purchase candidates.
22. A payment's gross amount must be represented as an integer in the currency's minor unit together with its ISO currency code. The integration must not perform currency conversion or combine amounts from different currencies.
23. Each completed payment must have one stable completion timestamp derived from Square's provider data. Use `card_details.card_payment_timeline.captured_at` when available. Otherwise freeze `updated_at` from the first observed `COMPLETED` response as an explicitly accepted estimate. This estimate can be later than actual completion and can affect tracking-start inclusion, reporting dates, and the seven-day recheck deadline. Never substitute Mithril's polling or delivery time. The user approved this exception to exact completion time during stage 6.
24. The completion timestamp chosen for a payment must remain stable across overlapping polls and later canonical updates.
25. For an in-scope completed payment with a `customer_id`, the integration must retrieve the canonical Square Customer profile and make its available email address and phone number accessible only to the server-side Meta-delivery boundary.
26. Square owns retrieval of contact candidates but does not perform Meta-specific normalization or hashing. Meta delivery owns those transformations.
27. An in-scope completed payment with at least one available email or phone candidate must be classified as eligible for delivery.
28. An in-scope completed payment without a `customer_id`, or whose customer profile has no usable email or phone candidate, must be rechecked hourly until seven days after the payment completion time.
29. During the seven-day recheck period, such a payment must be classified as waiting for customer information rather than unmatched or failed.
30. When the seven-day period ends, a payment still lacking a customer must be classified as unmatched because no customer is linked. A payment with a customer but no usable email or phone candidate must be classified as unmatched because no usable identifier is available.
31. A later canonical Square update that supplies customer linkage or usable contact information must allow a previously waiting or unmatched payment to be reconsidered idempotently.
32. Eligibility state and reason must be available to downstream delivery and dashboard consumers. Square must not assign Meta delivery states such as accepted, retryable failure, or permanently failed.

### Contract, security, and isolation

33. The Square integration must expose a server-side contract that gives Meta delivery the stable payment identity, completion timestamp, gross amount and currency, contact candidates, and eligibility outcome it needs without exposing polling checkpoints or Square client details.
34. Square payment IDs must remain the stable provider identity from which Meta delivery can derive a repeatable event ID.
35. Customer email addresses and phone numbers must never appear in browser API responses, application logs, provider-facing error messages, or operational status screens.
36. Fetch customer contacts on demand and keep them only in memory. Do not persist email, phone, hashes, customer IDs, or full Customer objects. Durable payment facts and eligibility support recovery; live contact reads retrieve the current Payment and then its Customer. This storage policy was approved during data-model design.
37. Every connection, synchronized record, checkpoint, and read operation must enforce the authenticated tenant boundary established by the application foundation.
38. One tenant must not be able to discover, read, overwrite, or trigger synchronization for another tenant's Square connection or data.

### Verification and acceptance

39. Automated verification must cover a successful OAuth connection, failed initial authorization, credential refresh or reconnection behavior, and the reconnection-required state through public application boundaries.
40. Synchronization verification must cover multiple Square locations, a location added after connection, pagination, overlapping windows, replay after interruption, duplicate responses, and checkpoint advancement only after complete success.
41. Payment verification must cover transitions into `COMPLETED`, deposit and balance payments, multiple currencies kept separate, delayed customer linkage, an empty customer profile, seven-day timeout, and later reconsideration after a canonical update.
42. Security verification must demonstrate tenant isolation and the absence of credentials and unredacted customer contact information from browser responses and captured logs.
43. Acceptance is complete when a controlled completed payment from any connected location is discovered by polling, reaches the correct eligibility state, and is available through the server-side Square-to-Meta contract with its original identity, amount, currency, and completion time.

## Explicit assumptions

1. Every location in the connected Square merchant account belongs in the tenant's attribution scope for the MVP.
2. Locations created after the initial connection must enter scope automatically without another authorization flow.
3. One Square merchant account per tenant is sufficient for the MVP.
4. Connecting Square and starting live tracking are separate actions. Prospective live tracking begins at the explicit tracking start time after the controlled activation test; no historical payment backfill is required.
5. Hourly synchronization latency is acceptable for the pilot.
6. Every completed Square payment source type is potentially eligible when it has a usable email or phone candidate.
7. Customer linkage and usable contact information are rechecked hourly for seven days after payment completion.
8. Raw email and phone candidates may cross the internal Square-to-Meta boundary on the server, but they may not cross a browser, log, or public operational boundary.
9. Meta delivery, rather than Square, owns provider-specific identifier normalization, hashing, action-source selection, event construction, delivery attempts, and acceptance state.
10. Different currencies must remain distinguishable and must not be summed without an explicitly introduced conversion policy.
11. Refunds are not ingested for the MVP. Local payment totals and submitted Purchase events are not adjusted for refunds.
12. The foundation's tenant identity, encrypted provider-credential service, background-loop lifecycle, API error envelope, and PostgreSQL durability remain the required platform boundaries.

## Open questions

1. Resolved during stage 6: use card capture time when supplied; otherwise freeze the first completed observation's provider update time as the user-approved estimate. Later observations do not replace either value.
2. The exact polling overlap duration, provider retry/backoff policy, and per-run safety limits will be resolved during high-level design after considering Square pagination and rate limits.
3. Resolved during data-model design: contacts are fetched on demand and never persisted.

## Out of scope

- Square refund ingestion, refund checkpoints, and local net-payment accounting. The agreed refund behavior is retained as a [deferred enhancement](../../mvp.md#deferred-enhancement-refund-reconciliation).
- Square payment or refund webhooks.
- Historical payment import before the tracking start time.
- Selecting or excluding individual Square locations.
- Connecting more than one Square merchant account per tenant.
- Creating, updating, merging, or deleting Square customers.
- Creating, capturing, canceling, or refunding Square payments.
- Square Orders, invoices, appointments, bookings, catalog, inventory, payroll, or team-member data.
- Manual customer matching or manual attribution.
- Currency conversion or aggregation across currencies.
- Meta identifier normalization and hashing, event construction, delivery, retry, or attribution reporting.
- Reversing Meta attribution when a Square refund occurs.
