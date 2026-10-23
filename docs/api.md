# MVP frontend API contract

Status: approved for parallel frontend and backend implementation.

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

## Reporting backend boundary

This build adds no dashboard or payment-issues HTTP endpoint. The previous draft contracts for Meta-attributed Purchase value, ROAS, and delivery diagnostics are superseded by the two-answer MVP scope.

Future dashboard handlers consume `LeadReportService.Get(ctx, tenantID, LeadReportQuery{StartDate, EndDate})`. It reads saved daily results and spend without provider calls or matching. Dates are inclusive `YYYY-MM-DD`, optional together; invalid dates, one missing date, or reversed ranges return `ErrReportingDateRange`.

The result includes `Notes` with “Historical reporting uses each ad’s current form settings. Past changes to those settings may affect the results.” whenever a saved report exists. This note also accompanies stale reports. The result contains requested/actual dates, account timezone, verified coverage start, payment `as_of`, last complete time, verified/converted lead counts, nullable conversion rate, unverified submission counts/reasons, spend, and matched gross revenue. Money uses integer minor units and explicit currency. Availability is `current`, `stale`, or `unavailable` for each metric group. Null means unavailable; successful empty coverage returns zero counts/money and null conversion rate. A mixed-currency receipt suppresses revenue rather than combining currencies.

The default selects the last three completed account-local months and labels any shorter verified period. Explicit uncovered ranges remain unavailable. Receipts follow the selected lead cohorts through `as_of`, even when completed after the selected calendar range.

Connection `meta.reporting_status` is `not_started` before reporting, `failed` when no complete report exists after failure, `stale` after a failed refresh with saved results or after 36 hours, and otherwise `current`. Credential loss retains same-scope saved results as stale. `last_reported_at` is the last successful complete publication for the current scope. `reporting_reason` is nullable: `lead_access_required`, `connection_unavailable`, `source_incomplete`, `refresh_failed`, or `refresh_overdue`. Account/merchant/timezone/currency changes cannot expose the old scope's results.

## Error codes added by the MVP

| HTTP status | Code | Meaning |
| --- | --- | --- |
| `409` | `connection_not_ready` | The provider must be connected or reauthorized first. |
| `409` | `asset_unavailable` | The selected Meta asset is not accessible to the connection. |
| `503` | `provider_unavailable` | Square or Meta is temporarily unavailable for an operation that requires a live provider call. |

Foundation error codes continue to apply. The future dashboard HTTP response contract is not defined by this build.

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

## Public homepage and waitlist

The public `/` homepage and invitation-only `/app` entry remain unchanged.
`POST /api/v1/waitlist` accepts a JSON body with an `email` string, trims and
lowercases it, and stores each normalized email once. It returns `204 No Content` for
both a new signup and a duplicate signup, preserving the original signup time.
Invalid requests return `400 invalid_request`. The endpoint is public; provider
connections still require tenant authentication. Migration `000009_waitlist`
and all already-applied upload migrations are retained.
