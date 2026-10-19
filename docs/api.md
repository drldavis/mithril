# MVP frontend API contract

Status: uploaded-report release contract.

## Conventions

- JSON endpoints use `/api/v1`, `snake_case` fields, and the Clerk bearer-token authentication defined by [the foundation API](foundation/api.md).
- The authenticated Tenant comes from the verified Clerk session. Requests never accept a Tenant ID.
- Money uses `{ "amount_minor": 240000, "currency": "USD" }` so values do not depend on floating-point arithmetic.
- Dates use `YYYY-MM-DD`. Timestamps use RFC 3339 UTC strings.
- OAuth callbacks are public browser routes. They validate server-generated state, complete the provider exchange, and redirect to the frontend; they do not return provider credentials to the browser.
- All JSON errors use the foundation envelope:

```json
{
  "error": {
    "code": "invalid_request",
    "message": "The request is invalid.",
    "request_id": "request-correlation-id"
  }
}
```

## Existing endpoint

### `GET /api/v1/me`

Returns the authenticated user and tenant context exactly as defined in [the foundation contract](foundation/api.md#current-application-context).

Query parameters: none.

## Provider connections

### `GET /api/v1/connections`

Returns everything the frontend needs to render Square and Meta connection state.

Query parameters: none.

Response `200`:

```json
{
  "square": {
    "status": "connected",
    "merchant_name": "Pineapple Carpet Cleaning",
    "last_synced_at": "2026-10-02T19:00:00Z",
    "sync_status": "current"
  },
  "meta": {
    "status": "connected",
    "ad_account": {
      "id": "act_123",
      "name": "Pineapple Ads",
      "currency": "USD",
      "timezone": "America/Denver"
    },
    "dataset": {
      "id": "456",
      "name": "Flywheel Purchases"
    },
    "last_reported_at": "2026-10-02T18:30:00Z",
    "reporting_status": "current",
    "reporting_reason": null
  },
  "tracking": {
    "status": "active",
    "started_at": "2026-10-01T16:00:00Z"
  }
}
```

Allowed values:

- Provider `status`: `disconnected`, `selection_required`, `delivery_authorization_required`, `connected`, or `needs_reauthorization`. Square does not use the two Meta setup statuses.
- `sync_status` and `reporting_status`: `not_started`, `current`, `stale`, or `failed`.
- Tracking `status`: `inactive` or `active`. `started_at` is null while inactive.

Provider-specific details are null when they are unavailable. A legitimate lack of synchronized or reported data uses `not_started`; it is not represented as a failed request.

### `POST /api/v1/connections/square/authorize`

Starts initial Square authorization or reconnection. Square authorization covers every location in the connected merchant account.

Request body:

```json
{}
```

Response `200`:

```json
{
  "authorization_url": "https://connect.squareup.com/oauth2/authorize?..."
}
```

The frontend navigates the browser to `authorization_url`.

### `GET /oauth/square/callback?code=...&state=...`

Square redirects the browser here. On success, the backend stores the encrypted connection and redirects to:

Query parameters:

| Name | Required | Meaning |
| --- | --- | --- |
| `state` | Yes | Opaque server-generated value that binds the callback to the tenant and authorization attempt. |
| `code` | On success | One-time Square authorization code exchanged only by the backend. |
| `error` | On provider denial/failure | Provider error indicator. It is mapped to a safe frontend result and is never forwarded verbatim. |

```text
/connections?provider=square&result=connected
```

On failure, it redirects with a safe code:

```text
/connections?provider=square&result=failed&code=authorization_failed
```

The frontend then reloads `GET /api/v1/connections`. OAuth codes, state, tokens, and raw provider errors never appear in the frontend redirect.

### `POST /api/v1/connections/meta/authorize`

Starts Meta user authorization for initial setup or reconnection. The backend creates or recovers the Flywheel dataset and automatically provisions the client system user for background work. There is no separate system-user login.

Request body:

```json
{}
```

An unknown purpose returns `400 invalid_request`.

Response `200`:

```json
{
  "authorization_url": "https://www.facebook.com/dialog/oauth?..."
}
```

The frontend navigates the browser to `authorization_url`.

### `GET /oauth/meta/callback?code=...&state=...`

Meta redirects the browser here. After a successful credential exchange, the backend redirects to:

Query parameters:

| Name | Required | Meaning |
| --- | --- | --- |
| `state` | Yes | Opaque server-generated value that binds the callback to the tenant and authorization attempt. |
| `code` | On success | One-time Meta authorization code exchanged only by the backend. |
| `error` | On provider denial/failure | Provider error indicator. It is mapped to a safe frontend result and is never forwarded verbatim. |

```text
/connections?provider=meta&result=authorized
```

The frontend reloads connection state. Meta remains `selection_required` until an ad account has been selected. Flywheel then finds or creates and associates a "Flywheel Purchases" dataset and provisions a customer system-user token through Meta's Business On Behalf Of API. If dataset setup succeeds but system-token provisioning or Page/lead access verification fails, `delivery_authorization_required` means the frontend retries the saved selection without another Meta login. Reconnection remains available if the saved ad account is no longer accessible; a new user grant clears that selection so another account can be chosen. When exactly one ad account is available, the frontend submits that account automatically and shows setup progress. It asks Kevin to choose only when multiple accounts are available. An already connected account does not trigger setup again. Kevin does not select or create a dataset. A callback failure redirects with `result=failed&code=authorization_failed` and no sensitive details.

### `GET /api/v1/connections/meta/assets`

Lists the ad accounts available to the authorized Meta connection.

Query parameters: none.

Response `200`:

```json
{
  "ad_accounts": [
    {
      "id": "act_123",
      "name": "Pineapple Ads",
      "currency": "USD",
      "timezone": "America/Denver"
    }
  ]
}
```

An empty array means authorization succeeded but no selectable ad account is available. If Meta must be reauthorized, the endpoint returns `409 connection_not_ready`.

### `PUT /api/v1/connections/meta/selection`

Selects the ad account used for reporting. The backend looks for a single dataset named "Flywheel Purchases" in the authorized Meta business, creates it only if none exists, associates it with this ad account for conversion delivery, and stores its ID. It does not select datasets with other names or ask Kevin to choose one. Repeating the same request or reconnecting reuses the stored dataset rather than creating another one. If setup fails after creation, a retry finds the dataset by name. Multiple name matches stop setup rather than choosing one. After dataset setup, Flywheel establishes or reuses the On Behalf Of relationship, mints a customer system-user token, assigns the selected ad account and authorized business Pages, verifies dataset and system-derived Page/lead access, and stores only the system token encrypted. Page setup failure returns `503 provider_unavailable`, retains the original encrypted user grant for retry, and leaves the connection in `delivery_authorization_required` instead of marking it connected. A provisioning failure preserves the dataset and can be retried with the same request.

Request body:

```json
{
  "ad_account_id": "act_123"
}
```

Response `200`:

```json
{
  "status": "connected",
  "ad_account": {
    "id": "act_123",
    "name": "Pineapple Ads",
    "currency": "USD",
    "timezone": "America/Denver"
  },
  "dataset": {
    "id": "456",
    "name": "Flywheel Purchases"
  }
}
```

Returns `400 invalid_request` when the ad account ID is malformed, `409 asset_unavailable` when the authenticated Meta connection cannot access the ad account, and `503 provider_unavailable` when Meta is temporarily unavailable during dataset setup. Current Meta permissions and dataset creation and association APIs must be verified during integration design.

## Uploaded reporting

The Data page uses Square plus user-uploaded Meta lead and daily-spend exports. Meta
connection endpoints above remain for compatibility; no Meta login, dataset, token,
or provider permission is required by uploaded reporting. `/connections` remains a
frontend callback alias for Data. The old Meta-attributed-revenue, ROAS and delivery
screen contracts are superseded.

The dashboard backend consumes `ReportingReadService.Report(ctx, tenantID, query)`;
it reads saved matching results and independently published spend, without provider
calls or request-time matching. Use the following HTTP interface from the frontend.

## `GET /api/v1/reporting/sources`

Headers: required `Authorization: Bearer <Clerk session token>`. Tenant comes from
that session; no tenant parameter is accepted. Path/query parameters: None.
Request body: None. Responses use `Cache-Control: no-store`.

Success `200`:

```json
{
  "timezone": "America/Denver",
  "currency": "USD",
  "square": {
    "status": "current",
    "payments_checked_through": "2026-10-09T18:00:00Z",
    "reason": null
  },
  "leads": {
    "latest_import": {
      "id": "9cde47ab-a726-452c-845d-736483ff11e5",
      "status": "succeeded",
      "submitted_at": "2026-10-09T17:00:00Z",
      "completed_at": "2026-10-09T17:01:00Z",
      "reason": null
    },
    "last_successful_import_at": "2026-10-09T17:01:00Z",
    "uploaded_periods": [{"start_date": "2026-09-01", "end_date": "2026-09-30"}]
  },
  "spend": {
    "latest_import": null,
    "last_successful_import_at": null,
    "uploaded_periods": []
  }
}
```

`timezone` is null before established; currency is always USD. `square.status` is
`not_started`, `processing`, `current`, `stale`, or `failed`; its timestamp is null
until reporting history has been successfully checked. Reasons are null or
`square_connection_required`, `square_reauthorization_required`, `square_refresh_failed`,
`refresh_overdue`. Ordinary Square connection details/authorization continue to use
existing `/api/v1/connections` endpoints without a new duplicate contract.

Both upload groups have the same shape. Successful file import and completed Square
matching are separate: new uploaded coverage may be ahead of the last published
matching results. Latest-import status is `queued`, `processing`,
`succeeded`, or `failed`. Dates describe supplied exports, not verified whole-account
coverage. Preserve gaps; a failed latest attempt does not clear successful periods.

Errors: `401 unauthenticated`, `403 forbidden`, `503 service_unavailable`, `500 internal`.
Each uses the existing envelope:

```json
{"error":{"code":"unauthenticated","message":"Authentication is required.","request_id":"request-correlation-id"}}
```

## `POST /api/v1/reporting/imports/preview`

Headers: required bearer authorization; `Content-Type: multipart/form-data` with
boundary. Path/query parameters: None. Request parts:

- `kind`: required text, `leads` or `spend`; one kind per batch.
- `files`: repeated required CSV file parts, 1–10 files, at most 25 MiB total file
  bytes and 100,000 total data rows. No ZIP or spreadsheet-workbook uploads.
- `metadata`: optional JSON part, shape below. File indexes are zero-based multipart
  file order. Missing metadata is detected or returned as required for review.
  Currency and tenant fields are not accepted.

```json
{
  "timezone": "America/Denver",
  "files": [
    {"file_index": 0, "start_date": "2026-09-01", "end_date": "2026-09-30"}
  ]
}
```

Timezone must be a valid IANA name. Saved timezone is reused; a conflicting explicit
value or export timezone is an error, not a silent settings change. Dates must be
provided together, inclusive YYYY-MM-DD, start <= end. Use actual export metadata
when present; individual row timestamps do not certify the export period. Caller
metadata cannot override a contradictory explicit export currency/date/account value.

Success `200` (including files needing correction):

```json
{
  "ready": true,
  "preview_token": "opaque-review-token",
  "expires_at": "2026-10-09T19:00:00Z",
  "kind": "leads",
  "timezone": "America/Denver",
  "currency": "USD",
  "required_fields": [],
  "files": [{
    "file_index": 0,
    "filename": "facebook-leads.csv",
    "row_count": 120,
    "start_date": "2026-09-01",
    "end_date": "2026-09-30",
    "period_source": "provided",
    "errors": [],
    "warnings": []
  }],
  "summary": {
    "new_records": 100,
    "updated_records": 5,
    "unchanged_records": 10,
    "excluded_records": 5,
    "excluded_by_reason": {"organic": 5}
  }
}
```

`ready=false` means at least one blocking error/required field; `preview_token` and
`expires_at` are null. Unknown dates/timezone/counts are null, never fabricated zero.
`period_source` is `export`, `provided`, or null. `required_fields` is an array such as
`["timezone", "files.0.start_date", "files.0.end_date"]`. Counts represent canonical
submission IDs or ad/day records, not matched people or conversion results. Duplicate
records in the batch are resolved only when consistent; contradictory same-ID records
are blocking rather than dependent on file order. Summary counts are null if the batch
cannot be classified. Explicitly non-USD spend blocks import; no currency prompt.

File errors/warnings have this shape, with safe explanations and no cell values:

```json
{"code":"missing_column","message":"The lead ID column is missing. Download a new lead export.","row":null,"column":"id"}
```

Row is a one-based data-row index, excluding the header. File diagnostic codes:
`unsupported_export`, `missing_column`, `invalid_row`, `invalid_date`, `invalid_amount`,
`unsupported_currency`, `conflicting_record`, `account_mismatch`, `timezone_mismatch`,
`date_range_mismatch`, `missing_contact`, `unknown_source`, `test_submission`, `organic`.
A missing contact is a warning/unverified submission, not automatically a malformed file.
No actual contact values, raw lines or provider credentials are returned.

Preview makes no report changes. A ready token is tenant-bound, expires after one
hour, and binds the reviewed file bytes, metadata and source revision. Replacing or
removing a file requires previewing the remaining batch again. Cancel needs no endpoint.

Errors: `400 invalid_request` (invalid multipart/metadata), `413 upload_too_large`,
`415 unsupported_media_type`, `401 unauthenticated`, `403 forbidden`,
`503 service_unavailable`, `500 internal`. All use the existing envelope:

```json
{"error":{"code":"upload_too_large","message":"Upload at most 10 CSV files, totaling no more than 25 MiB and 100,000 rows.","request_id":"request-correlation-id"}}
```

## `POST /api/v1/reporting/imports`

Headers: required bearer authorization, required `Idempotency-Key` UUID, required
multipart Content-Type. Path/query parameters: None. Request parts:

- `preview_token`: required text returned by a ready preview.
- `files`: the same file bytes and file order reviewed by that preview.

No metadata override is accepted; the token identifies the reviewed metadata.

Success `202`:

```json
{
  "id": "9cde47ab-a726-452c-845d-736483ff11e5",
  "kind": "leads",
  "status": "queued",
  "submitted_at": "2026-10-09T18:10:00Z"
}
```

Repeating an accepted request with the same key/content returns the same import ID
and original acceptance body, including after token expiration. A changed body under
the same key conflicts. Accepted imports apply all reviewed files or none; previously
published results remain readable while processing. Upload acceptance does not mean
Square matching has completed. No Square or Meta connection is needed to accept files. A later spend upload updates
explicit ad/day records; omitted ads/days do not erase previous imports. Explicit
zero rows can correct prior nonzero values.

Errors: `400 invalid_request`, `401 unauthenticated`, `403 forbidden`,
`409 preview_changed` (files/metadata/source changed; review again),
`409 idempotency_conflict`, `410 preview_expired`, `413 upload_too_large`,
`415 unsupported_media_type`, `503 service_unavailable`, `500 internal`.
All use the existing envelope:

```json
{"error":{"code":"preview_changed","message":"The upload needs to be reviewed again before importing.","request_id":"request-correlation-id"}}
```

## `GET /api/v1/reporting/imports/{import_id}`

Headers: required bearer authorization. Path: required import UUID. Query: None.
Request body: None. Responses use `Cache-Control: no-store`.

Success `200`:

```json
{
  "id": "9cde47ab-a726-452c-845d-736483ff11e5",
  "kind": "leads",
  "status": "succeeded",
  "submitted_at": "2026-10-09T18:10:00Z",
  "completed_at": "2026-10-09T18:10:02Z",
  "files": [{"file_index":0,"filename":"facebook-leads.csv","row_count":120,"start_date":"2026-09-01","end_date":"2026-09-30","period_source":"provided","errors":[],"warnings":[]}],
  "summary": {"new_records":100,"updated_records":5,"unchanged_records":10,"excluded_records":5,"excluded_by_reason":{"organic":5}},
  "failure": null
}
```

Status: `queued`, `processing`, `succeeded`, `failed`. Completed time is null while
pending. Failed import has `failure` shaped as
`{"code":"import_failed","message":"The import could not be completed. Please upload the files again."}`;
`source_changed` instead asks for a new preview. Failure never exposes internal errors.
Success refers to imported facts. Square checking/calculation readiness is separately
visible in source status and dashboard availability, including when Square is absent.

Errors: `400 invalid_request` (malformed UUID), `404 not_found` (also another tenant's
ID), `401 unauthenticated`, `403 forbidden`, `503 service_unavailable`, `500 internal`.
All use the existing envelope:

```json
{"error":{"code":"not_found","message":"The requested resource was not found.","request_id":"request-correlation-id"}}
```

## `GET /api/v1/dashboard`

Headers: required bearer authorization. Path: None. Optional query `start_date` and
`end_date`, inclusive YYYY-MM-DD; both supplied or both omitted, start <= end. Omission
selects the last three completed calendar months in the saved reporting timezone.
Request body: None. Responses use `Cache-Control: no-store`.

Success `200`:

```json
{
  "label": "Results for uploaded leads",
  "date_range": {"start_date":"2026-07-01","end_date":"2026-09-30","timezone":"America/Denver"},
  "actual_date_range": {"start_date":"2026-09-01","end_date":"2026-09-30"},
  "lead_uploaded_periods": [{"start_date":"2026-09-01","end_date":"2026-09-30"}],
  "spend_uploaded_periods": [],
  "payments_checked_through": "2026-10-09T18:00:00Z",
  "results_updated_at": "2026-10-09T18:11:00Z",
  "leads": {
    "status":"current","reason":null,
    "verified_count":100,"converted_count":25,"conversion_rate":0.25,
    "unverified_submission_count":4,"unverified_reasons":{"missing_contact":4}
  },
  "spend": {"status":"unavailable","reason":"not_uploaded","money":null},
  "revenue": {"status":"current","reason":null,"money":{"amount_minor":750000,"currency":"USD"}},
  "notes": ["Results describe uploaded leads, not every lead in your Meta account.","Revenue includes gross Square payments collected after those leads; recent leads may still convert."]
}
```

This implements the previously unimplemented frontend URL with the approved two-answer
response; the old frontend Meta-attribution/delivery response shape is superseded.

Group status is `current`, `stale`, or `unavailable`. Reasons: null, `not_uploaded`,
`timezone_required`, `outside_uploaded_periods`, `processing`,
`square_connection_required`, `square_reauthorization_required`, `square_refresh_failed`,
`refresh_overdue`, `mixed_currency`. An unavailable group's counts/money/rate are null;
a known zero is numeric zero. Rate is a fraction from 0 to 1 or null when no verified
leads exist. Unverified reason counts use the existing matching service's safe reasons.

`current` means successful processing for the supplied period; it does not mean recent
Meta data was fetched. Stale values retain their last successful as-of timestamp and lead coverage. While
new leads await matching, prior values are stale with reason `processing`; do not
label them as results for the newly imported coverage.
Spend/revenue are gross USD minor units; non-USD matched receipts make revenue unavailable
without hiding conversions. Missing spend never blocks leads/revenue. Spend is evaluated
for the actual lead period shown, never silently compared over a different period.

For an omitted range, `actual_date_range` may be the most recent contiguous uploaded
lead period within the requested three months; show the shorter range explicitly.
An explicit range is never silently truncated: incomplete lead coverage makes lead and
revenue totals unavailable. Spend availability is assessed independently. Uploaded-period
arrays preserve gaps. An unconfigured report returns nullable timezone and null default
dates/actual range with `timezone_required`, not dates guessed from the server timezone.
Payments/results timestamps are null before successful processing. Counts never claim
that a missing Square match proves there was no payment outside identifiable history.

Errors: `400 invalid_date_range`, `401 unauthenticated`, `403 forbidden`,
`503 service_unavailable`, `500 internal`; source/credential unavailability is a `200`
with the group availability above, not an HTTP error. All errors use the existing envelope:

```json
{"error":{"code":"invalid_date_range","message":"Provide both dates in YYYY-MM-DD format, with the start on or before the end.","request_id":"request-correlation-id"}}
```

## Deferred

- Disconnect endpoints.
- Manual synchronization or reporting refresh endpoints.
- Tracking activation through the frontend; pilot activation remains an operational step.
- Editing unmatched payments or manually attributing them.
- Refund and net-payment endpoints.
- Campaign or ad breakdowns.

## Public privacy policy

### `GET /privacy` and `HEAD /privacy`

Authentication: none. Path/query parameters: none. Request body: none.

Response `200`: `Content-Type: text/html; charset=UTF-8`, `Cache-Control: no-cache`.
GET returns the complete Flywheel privacy policy as readable HTML without JavaScript;
HEAD returns the same status and headers with no body. The route does not query the
database or connected providers.
