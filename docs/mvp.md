# MVP: Paid leads becoming customers

## Goal

For Kevin Davis at Pineapple Carpet Cleaning, answer two questions:

1. How many paid Facebook/Instagram Instant Form leads became new paying Square customers?
2. How much did Kevin spend on lead-form ads, and how much gross revenue came from those matched new customers?

Mithril imports paid form submissions and matches their contact evidence to Square customers. These are observed matches, not a claim that advertising caused every receipt. Meta-attributed Purchase value, ROAS, CAPI delivery, and payment delivery diagnostics are outside the current product scope.

## Connections

Kevin signs into Flywheel and connects Square once. On Data, he uploads original
English Facebook/Instagram Instant Form lead CSVs and Ads Manager daily-spend CSVs.
A tutorial explains the export steps. Each batch is reviewed before confirmation;
files are validated together and never partly published. Retry uncertainty preserves
the same upload identity. No Meta OAuth, dataset, token or Tech Provider setup is
required for this release. Existing Meta connection capabilities remain preserved.

Square covers all locations in the connected merchant, including inactive locations.
One upload ad-account context and USD are supported per tenant. Ask for the actual
ad-account timezone once and remember it; never infer it from browser or lead offsets.
Credentials and customer contacts never appear in reporting responses or logs.

## Lead conversion

Group consistent paid form submissions into unique people using normalized email and phone. Their earliest known paid submission determines their cohort date. Organic and explicitly marked test submissions are excluded; an export without a test marker cannot prove universal test detection. Names help detect conflicts but never establish a match by themselves. Shared contacts with contradictory identity evidence remain unverified.

A matched person becomes a new paying customer only if their first provable Square payment is after their lead submission. Prior customers are excluded from the conversion numerator and denominator. Repeated consistent Square customer profiles may contribute payments to the same person. Each person converts once.

The conversion rate is converted people divided by verified lead people. Keep missing contacts, identity conflicts, and uncertain payment timing outside that denominator, and expose them as **unverified form submissions**. Zero verified leads gives a null conversion rate. Fully checked history without a matching payment gives a verified non-conversion so far.

## Spend and receipts

Spend comes from the daily export filtered to Instant forms, including ads with no
submissions and deleted ads with delivery data. The CSV cannot prove the selected
filter, so the tutorial and review explain that scope. Export dates supplied during
review define coverage, including missing daily detail as zero additional spend.
This sparse-export assumption awaits a populated Ads Manager comparison. Empty or
summary-only exports cannot prove a zero and are rejected. Repeated ad/day keys update
rather than add; omitted keys never erase earlier spend.

Revenue sums distinct completed Square `total_money` receipts after the matched person's first lead through the report's `as_of`. Deposits and balances are separate receipts; repeat receipts count without counting another converted person. Gross receipts include taxes and tips. Refund subtraction and currency conversion are deferred. Different receipt currencies make the single revenue comparison unavailable while retaining conversion counts and spend when independently available.

## Dates and completeness

Default to the last three completed calendar months in the selected ad account's IANA timezone. New accounts may have a shorter verified period because Meta lead downloads are limited to 90 days. Label the actual period. An explicit requested range is never silently shortened.

Lead and spend dates use the ad account timezone; payment ordering uses original instants. Square card capture provides exact completion when trustworthy. Otherwise ordinary creation/update timestamps bound completion; equality, overlapping bounds, and offline/external uncertainty remain unverified. The legacy delivery completion estimate is not exact reporting evidence.

Revenue follows the lead cohort, not the payment calendar month. A September lead paying in November updates the September cohort. There is no conversion deadline. Reports show conversions **so far**, and recent cohorts may still convert later.

## Refresh and reads

Import workers recover queued work at startup and check every minute. Lead and spend
imports publish independently. Square matching runs after changed input, then at least
daily (24 hours), with hourly retries after failures. Historical payments are collected
initially; subsequent updates overlap by five minutes and all linked customer evidence
is rechecked. No automatic Meta reporting worker runs in the default application.

Matching runs in the background. Results publish atomically with their input revision,
lead coverage and Square scope. A new upload cannot relabel old totals as recalculated.
Requests aggregate saved results only. Failures retain the last completed values and
original payment as-of; results are stale after a failed refresh or 24 hours. Missing
data is unavailable/null, distinct from a verified zero. Lead conversion, spend and
revenue availability are independent.

The Overview exposes the two answers through `GET /api/v1/dashboard`. Default dates
are computed server-side; only the default may use a shorter contiguous uploaded
period. Explicit gaps remain unavailable. Data shows import and payment freshness
separately via `GET /api/v1/reporting/sources`.

## Delivery and pilot boundaries

Existing Square ingestion and Meta connection infrastructure remain available. Reporting reuses the payment table, but historical backfill creates `reporting_only` rows and never activates tracking or makes them delivery candidates. Any future CAPI optimization work is separate from answering these two questions.

This release includes the Data/upload screens and two-answer Overview. Live event delivery and pilot activation remain separate. Populated exports and same-scope Ads Manager totals still require comparison before claiming live-provider accuracy. Synthetic fixtures verify matching and import behavior without closing that live check.

## Deferred enhancement: refund reconciliation

Refund ingestion, net revenue, chargebacks, job grouping, advertising incrementality, Meta attribution windows, campaign optimization, and generalized onboarding are outside this release.
