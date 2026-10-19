# MVP project breakdown

The [MVP](mvp.md) now answers paid-lead conversion and ad spend versus matched-customer gross receipts. CAPI delivery is optional future optimization work and is not required to answer either question.

| Project | Outcome | Depends on |
| --- | --- | --- |
| 1. Application foundation | Secure access, persistence, encrypted credentials, Railway hosting | None |
| 2. Square integration | Connected merchant, payments, customer evidence, credential maintenance | 1 |
| 3. Meta connection | Preserved authorization, account and dataset/system-user infrastructure | 1 |
| 4. Lead and spend reporting | Matched lead cohorts, form-ad spend, saved results and freshness | 2 |
| 5. Dashboard | The two MVP answers using saved reporting results | 4 |
| 6. Pilot activation | Validated live operation against Kevin's accounts | 1–5 |

## 1. Application foundation

Own authentication, tenant isolation, application startup, database migrations, credential encryption, and background supervision. Preserve existing foundation contracts and deployment checks.

## 2. Square integration

Own OAuth, token renewal, canonical payment reads across all locations, and customer retrieval. Existing hourly ingestion remains independent of reporting. Reporting reuses the shared payment table and credential lifecycle, retaining its own historical coverage and matching evidence. Its backfill must not activate tracking or become conversion delivery input.

## 3. Meta connection

Existing Meta OAuth, selected account, dataset and system-user provisioning are
preserved. Automatic Meta reporting and CAPI delivery are outside the uploaded-report
release and are not prerequisites for either app answer. Future optimization work
must coordinate shared payment fields, migrations and application wiring.

## 4. Lead and spend reporting

Own durable Instant Form lead and ad/day spend uploads, historical Square collection, contact matching, reporting-specific encrypted evidence, saved daily cohort results, scope-bound coverage, scheduling, and freshness.

Acceptance requires:

- Unique verified paid lead people and converted new customers, with unverified submission counts/reasons.
- Distinct gross receipts after the first lead, excluding prior payers and uncertain timing.
- Tutorial-filtered Instant Form ad spend, including ads without leads and deleted ads with delivery data; declared export dates determine coverage.
- Account-local cohort dates, three completed months by default, explicit shorter verified backfill range.
- Complete pagination, idempotent revisions, atomic publication, retained successful results after failure, and tenant/scope isolation.
- Saved-report HTTP reads with nullable unavailable values and separate upload/payment freshness.
- Public-interface tests and populated provider reconciliation before claiming live accuracy.

The active plan is [uploaded reports](pipeline/report-uploads/implementation-plan.md).
The earlier [automatic reporting plan](pipeline/meta-reporting/implementation-plan.md)
is historical. Upload revision, coverage and currency rules supersede automatic Meta
collection for this release. Populated export reconciliation remains outstanding.

## 5. Dashboard

Data supports Square connection, export tutorials, multi-file review, confirmation and
recovery. Overview consumes `GET /api/v1/dashboard` to show converted/verified people,
unverified submissions and spend versus matched gross receipts, with actual cohort
dates, payment as-of and independent freshness. Recent leads may pay later. No ROAS,
Meta-attributed purchase value, delivery metrics or payment-attention screen.

## 6. Pilot activation

Requires explicit authorization. Validate populated lead and daily-spend exports, compare form-ad spend with Ads Manager using the same dates/timezone/currency, and manually reconcile sample new/prior customers and gross receipts against Square. Empty test accounts cannot validate those outcomes.

## Shared boundaries

Reporting owns its storage and service code. Keep shared routing, configuration,
composition and lockfiles minimal. Migration `000008_report_uploads` follows existing
`000007`; coordinate numbering before integrating concurrent branches.

Existing connection endpoints remain for compatibility. Uploaded report HTTP contracts
are in [api.md](api.md). Preserve encrypted credentials, tenant boundaries and tracking
protection; historical reporting payments remain `reporting_only`.
