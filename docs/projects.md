# MVP project breakdown

The [MVP](mvp.md) now answers paid-lead conversion and ad spend versus matched-customer gross receipts. CAPI delivery is optional future optimization work and is not required to answer either question.

| Project | Outcome | Depends on |
| --- | --- | --- |
| 1. Application foundation | Secure access, persistence, encrypted credentials, Railway hosting | None |
| 2. Square integration | Connected merchant, payments, customer evidence, credential maintenance | 1 |
| 3. Meta connection | Authorization, account selection, existing dataset/system-user setup, Page grants | 1 |
| 4. Lead and spend reporting | Matched lead cohorts, form-ad spend, saved results and freshness | 2, Meta connection from 3 |
| 5. Dashboard | The two MVP answers using saved reporting results | 4 |
| 6. Pilot activation | Validated live operation against Kevin's accounts | 1–5 |

## 1. Application foundation

Own authentication, tenant isolation, application startup, database migrations, credential encryption, and background supervision. Preserve existing foundation contracts and deployment checks.

## 2. Square integration

Own OAuth, token renewal, canonical payment reads across all locations, and customer retrieval. Existing hourly ingestion remains independent of reporting. Reporting reuses the shared payment table and credential lifecycle, retaining its own historical coverage and matching evidence. Its backfill must not activate tracking or become conversion delivery input.

## 3. Meta connection

Own OAuth, selected ad account, Flywheel dataset setup, and system-user provisioning. Use the user login to provision system-user Page/lead access automatically; workers derive Page grants from that system user. Missing lead access must be explicit without breaking existing setup.

Conversion delivery work previously included in Project 3 is outside the revised MVP answers. Reporting has no dependency on CAPI event acceptance or Meta purchase attribution. Keep any separate delivery branch isolated and coordinate shared payment fields, migrations, and startup wiring before integration.

## 4. Lead and spend reporting

Own paid Instant Form retrieval, ad/day spend retrieval, historical Square collection, contact matching, reporting-specific encrypted evidence, saved daily cohort results, scope-bound coverage, scheduling, and freshness.

Acceptance requires:

- Unique verified paid lead people and converted new customers, with unverified submission counts/reasons.
- Distinct gross receipts after the first lead, excluding prior payers and uncertain timing.
- Form-ad spend including ads with no submissions; historical classification uses current form settings with an explicit limitation note; unknown current settings remain unavailable.
- Account-local cohort dates, three completed months by default, explicit shorter verified backfill range.
- Complete pagination, idempotent revisions, atomic publication, retained successful results after failure, and tenant/scope isolation.
- An internal report interface with nullable unavailable values and real freshness in the existing connections endpoint.
- Public-interface tests and populated provider reconciliation before claiming live accuracy.

The implementation plan is [paid lead reporting](pipeline/meta-reporting/implementation-plan.md). Historical reporting uses the current-settings assumption approved on 2026-10-07. Every saved report exposes its limitation note; populated live reconciliation remains outstanding.

## 5. Dashboard

Consume `LeadReportService.Get` from the future backend. Show conversion count/rate and spend versus matched gross receipts, actual cohort dates, payment `as_of`, freshness, and unverified submissions. Explain that recent leads can pay later. Do not reintroduce ROAS, Meta-attributed Purchase value, CAPI delivery metrics, or payment-attention screens into the MVP.

Dashboard endpoints and UI are not part of Project 4. Define their contract separately from the internal saved-report interface.

## 6. Pilot activation

Requires explicit authorization. Validate Page permissions and lead retrieval with populated accounts, compare form-ad spend with Ads Manager using the same dates/timezone/currency, and manually reconcile sample new/prior customers and gross receipts against Square. Empty test accounts cannot validate those outcomes.

## Shared boundaries

Reporting owns its storage and service code. Keep routing, config, application composition, and lockfile changes minimal. Reconcile migration numbering before integration: this reporting branch uses migration `000007` after main's `000006`; a concurrent branch must not independently introduce a different `000007`.

Existing connection endpoints remain defined in [the API contract](api.md). Reporting adds freshness metadata without adding a dashboard route. Preserve encrypted credentials, tenant boundaries, and the existing tracking-start protection on every branch.
