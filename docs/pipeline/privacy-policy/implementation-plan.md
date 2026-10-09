# Public privacy policy

User-authorized follow-up to reporting: commit reporting, add a public privacy policy, merge main, deploy, verify its HTTPS URL, configure Meta and publish the app if its checklist permits. Operator confirmed: Flywheel, operated by Dallin Davis; privacy/deletion contact dallinrldavis@gmail.com.

## Outcome and architecture

Anonymous GET /privacy → explicit Echo route → embedded HTML policy. HEAD returns matching status and content type with no body. No authentication, database/provider reads or JavaScript. The policy remains accessible when the database is unhealthy. Existing SPA routes stay unchanged.

## One implementation commit

Commit: `Serve a public Flywheel privacy policy`

Files: internal/handler/privacy.go, internal/handler/privacy.html, internal/httpapi/router.go, internal/httpapi/router_test.go, docs/api.md, this plan.

1. Embed a responsive, accessible HTML page in the Go binary and register GET/HEAD /privacy before the SPA fallback.
2. Describe actual account identity, Meta business/ad/Page/form/lead/spend data, Square merchant/customer/completed payment data; matching and reporting purpose; provider and hosting/auth processing; encrypted credentials/contact evidence; purpose-limited retention and email access/correction/deletion requests. Identify the confirmed operator/contact. Do not invent fixed retention, certifications, automatic deletion workflows or CAPI delivery. Include an effective date.
3. Document anonymous endpoints with no params/request body; 200 text/html (HEAD empty). No new configuration, dependency, schema, dashboard, or deletion API.
4. Verify through the public router that anonymous GET/HEAD work with an unhealthy database and no auth setup, deliver readable policy/contact instead of SPA fallback, have HTML content type and empty HEAD body. Inspect page in visible Playwright at desktop/mobile widths, save screenshots, ensure no overflow and no script dependency.

Verification: go test ./internal/httpapi ./internal/handler; make verify; restore local web build with npm --prefix web run build afterward. Cold implementation review includes complete diff/untracked files and results. No extra whole-feature review for this single commit.

## Release

Merge authorized changes into latest origin/main without overwriting other work; push main, follow CI/Railway, verify public /privacy HTTPS GET/HEAD and /health. Set this verified URL in Meta app basic settings and publish if its requirements allow. Do not invent answers to additional business attestations. Report any remaining provider blockers and distinguish app publication from populated conversion validation.

## Assumptions and limits

The user authorized the commit/merge/deploy/Meta publication sequence. The provided operator/contact are public. The policy describes current service behavior, not legal certification. No new product decision remains open. Existing synthetic form's placeholder can be replaced with the real policy where Meta permits; no personal-profile changes.
