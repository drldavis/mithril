# MVP: Paid leads becoming customers

## Goal

For Kevin Davis at Pineapple Carpet Cleaning, answer two questions:

1. How many paid Facebook/Instagram Instant Form leads became new paying Square customers?
2. How much did Kevin spend on lead-form ads, and how much gross revenue came from those matched new customers?

Mithril imports paid form submissions and matches their contact evidence to Square customers. These are observed matches, not a claim that advertising caused every receipt. Meta-attributed Purchase value, ROAS, CAPI delivery, and payment delivery diagnostics are outside the current product scope.

## Connections

Kevin signs into the Railway website and authorizes Square and Meta himself. Reuse existing OAuth, selected ad account, encrypted credentials, dataset setup, and system-user provisioning. Reporting additionally needs Page grants and lead retrieval permission. Missing reporting permission must not destroy the existing connection or masquerade as zero leads.

Square covers every location in the connected merchant account, including retained inactive locations. Meta covers the selected ad account. The tenant comes from authenticated application context; credentials and customer contacts never appear in browser responses or logs.

## Lead conversion

Group consistent paid form submissions into unique people using normalized email and phone. Their earliest known paid submission determines their cohort date. Organic/test submissions are excluded. Names help detect conflicts but never establish a match by themselves. Shared contacts with contradictory identity evidence remain unverified.

A matched person becomes a new paying customer only if their first provable Square payment is after their lead submission. Prior customers are excluded from the conversion numerator and denominator. Repeated consistent Square customer profiles may contribute payments to the same person. Each person converts once.

The conversion rate is converted people divided by verified lead people. Keep missing contacts, identity conflicts, and uncertain payment timing outside that denominator, and expose them as **unverified form submissions**. Zero verified leads gives a null conversion rate. Fully checked history without a matching payment gives a verified non-conversion so far.

## Spend and receipts

Spend includes paid lead-form ads, including ads with no submissions, during the selected cohort dates. It excludes other ads. Historical reporting classifies ads using their current form settings. Reports must state that past changes to those settings may affect results. Unknown or inaccessible current settings remain unavailable, not zero. This disclosed assumption was approved on 2026-10-07; it does not replace the live comparison with Ads Manager.

Revenue sums distinct completed Square `total_money` receipts after the matched person's first lead through the report's `as_of`. Deposits and balances are separate receipts; repeat receipts count without counting another converted person. Gross receipts include taxes and tips. Refund subtraction and currency conversion are deferred. Different receipt currencies make the single revenue comparison unavailable while retaining conversion counts and spend when independently available.

## Dates and completeness

Default to the last three completed calendar months in the selected ad account's IANA timezone. New accounts may have a shorter verified period because Meta lead retrieval is limited to recent history. Label the actual period. An explicit requested range is never silently shortened.

Lead and spend dates use the ad account timezone; payment ordering uses original instants. Square card capture provides exact completion when trustworthy. Otherwise ordinary creation/update timestamps bound completion; equality, overlapping bounds, and offline/external uncertainty remain unverified. The legacy delivery completion estimate is not exact reporting evidence.

Revenue follows the lead cohort, not the payment calendar month. A September lead paying in November updates the September cohort. There is no conversion deadline. Reports show conversions **so far**, and recent cohorts may still convert later.

## Refresh and reads

At startup and hourly, check which tenants need reporting refresh. Refresh successful reports at least daily and retry failed attempts on the next hourly check. Re-read retrievable leads and the recent 90 full local spend dates; collect Square history initially, then overlapped updates. Recheck contact evidence for every payment-linked customer.

Matching runs in the background. Save facts, daily cohort results, spend, and scope-bound coverage in one transaction. Request-time reads aggregate saved results; they do not call providers, decrypt contacts, or rerun matching. A failed refresh preserves the last successful results and their original `as_of`.

Expose `not_started`, `current`, `stale`, or `failed` reporting freshness. A failed refresh after success is stale; failure without a complete report is failed. Results older than 36 hours are stale. Missing data is null/unavailable, distinct from a successful empty period's zero.

## Delivery and pilot boundaries

Existing Square ingestion and Meta connection infrastructure remain available. Reporting reuses the payment table, but historical backfill creates `reporting_only` rows and never activates tracking or makes them delivery candidates. Any future CAPI optimization work is separate from answering these two questions.

This build exposes a server-side reporting interface and connection freshness. Dashboard HTTP endpoints, UI, live event delivery, and pilot activation are separate work. Populated read-only reconciliation must compare form submissions, Ads Manager spend, and sample matched Square receipts before claiming live accuracy.

## Deferred enhancement: refund reconciliation

Refund ingestion, net revenue, chargebacks, job grouping, advertising incrementality, Meta attribution windows, campaign optimization, and generalized onboarding are outside this release.
