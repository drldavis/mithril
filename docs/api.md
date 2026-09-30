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
    "reporting_status": "current"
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

Starts Meta authorization. The default `setup` purpose requests a user token to create or recover the Flywheel dataset and provision the customer system user. Reconnection uses the same purpose.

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

The frontend reloads connection state. Meta remains `selection_required` until an ad account has been selected. Flywheel then finds or creates and associates a "Flywheel Purchases" dataset and provisions a customer system-user token through Meta's Business On Behalf Of API. If dataset setup succeeds but token provisioning fails, `delivery_authorization_required` means the frontend retries the saved selection without another Meta login. Reconnection remains available if the saved ad account is no longer accessible; a new grant clears that selection so another account can be chosen. When exactly one ad account is available, the frontend submits that account automatically and shows setup progress. It asks Kevin to choose only when multiple accounts are available. An already connected account does not trigger setup again. Kevin does not select or create a dataset. A callback failure redirects with `result=failed&code=authorization_failed` and no sensitive details.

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

Selects the ad account used for reporting. The backend looks for a single dataset named "Flywheel Purchases" in the authorized Meta business, creates it only if none exists, associates it with this ad account for conversion delivery, and stores its ID. It does not select datasets with other names or ask Kevin to choose one. Repeating the same request or reconnecting reuses the stored dataset rather than creating another one. If setup fails after creation, a retry finds the dataset by name. Multiple name matches stop setup rather than choosing one. After dataset setup, Flywheel establishes or reuses the On Behalf Of relationship, mints a customer system-user token, assigns the selected ad account, verifies dataset access, and stores that token encrypted. A provisioning failure preserves the dataset and can be retried with the same request.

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

## Dashboard

### `GET /api/v1/dashboard?start_date=2026-09-01&end_date=2026-09-30`

Both dates are inclusive. Meta metrics use the reporting convention named in the response; Square metrics use payment completion time. The response may contain stale or unavailable Meta reporting alongside current Square coverage.

Query parameters:

| Name | Required | Format | Meaning |
| --- | --- | --- | --- |
| `start_date` | Yes | `YYYY-MM-DD` | First included reporting date. |
| `end_date` | Yes | `YYYY-MM-DD` | Last included reporting date; must be on or after `start_date`. |

Response `200`:

```json
{
  "date_range": {
    "start_date": "2026-09-01",
    "end_date": "2026-09-30",
    "timezone": "America/Denver"
  },
  "meta": {
    "status": "current",
    "spend": {
      "amount_minor": 240000,
      "currency": "USD"
    },
    "attributed_revenue": {
      "amount_minor": 780000,
      "currency": "USD"
    },
    "roas": 3.25,
    "last_refreshed_at": "2026-10-02T18:30:00Z",
    "attribution_setting": "7-day click, 1-day view",
    "reporting_date_basis": "impression"
  },
  "square": {
    "status": "current",
    "completed_payment_value": {
      "amount_minor": 925000,
      "currency": "USD"
    },
    "sent_payment_value": {
      "amount_minor": 795000,
      "currency": "USD"
    },
    "coverage_percent": 85.95,
    "sent_payment_count": 64,
    "unmatched_payment_count": 10,
    "unmatched_payment_value": {
      "amount_minor": 130000,
      "currency": "USD"
    },
    "delivery_attention_count": 0,
    "last_synced_at": "2026-10-02T19:00:00Z"
  }
}
```

Allowed `meta.status` and `square.status` values are `current`, `stale`, and `unavailable`.

- A legitimate zero is a money object whose `amount_minor` is `0`.
- When a section is unavailable, its money, ratio, count, and freshness fields are null.
- When spend is zero, `roas` is null.
- `coverage_percent` is null when completed payment value is zero.
- Different currencies are never added together. The response preserves the currency of each source; pilot activation verifies that the connected accounts use the intended currency.
- The endpoint returns `400 invalid_date_range` when dates are missing, invalid, or reversed.

## Payments needing attention

### `GET /api/v1/payment-issues?start_date=2026-09-01&end_date=2026-09-30&category=unmatched&limit=50`

Lists only the safe payment details required by the read-only review screens. `category` is `unmatched` or `delivery_attention`. Dates are inclusive and use payment completion time. `limit` defaults to 50 and may be 1–100.

Query parameters:

| Name | Required | Format / allowed values | Meaning |
| --- | --- | --- | --- |
| `start_date` | Yes | `YYYY-MM-DD` | First included payment-completion date. |
| `end_date` | Yes | `YYYY-MM-DD` | Last included payment-completion date; must be on or after `start_date`. |
| `category` | Yes | `unmatched`, `delivery_attention` | Type of payment issue to return. |
| `cursor` | No | Opaque string | `next_cursor` from the previous response. Omit for the first page. |
| `limit` | No | Integer from 1–100 | Maximum issues returned; defaults to 50. |

Response `200`:

```json
{
  "issues": [
    {
      "id": "internal-payment-id",
      "completed_at": "2026-09-14T21:05:00Z",
      "amount": {
        "amount_minor": 13000,
        "currency": "USD"
      },
      "category": "unmatched",
      "reason": "no_usable_customer_identifier"
    }
  ],
  "next_cursor": null
}
```

Allowed reasons:

- Unmatched: `customer_not_linked`, `no_usable_customer_identifier`.
- Delivery attention: `delivery_failed`, `delivery_outcome_unknown`.

The response never contains customer names, email addresses, phone numbers, Meta payloads, provider credentials, or raw provider errors. An empty result is `200` with an empty `issues` array. An invalid cursor, category, limit, or date range returns `400 invalid_request`.

## Error codes added by the MVP

| HTTP status | Code | Meaning |
| --- | --- | --- |
| `400` | `invalid_date_range` | Dates are missing, invalid, or reversed. |
| `409` | `connection_not_ready` | The provider must be connected or reauthorized first. |
| `409` | `asset_unavailable` | The selected Meta asset is not accessible to the connection. |
| `503` | `provider_unavailable` | Square or Meta is temporarily unavailable for an operation that requires a live provider call. |

Foundation error codes continue to apply. Dashboard reads normally return partial or stale data with `200` rather than failing because a provider refresh is temporarily unavailable.

## Deferred

- Disconnect endpoints.
- Manual synchronization or reporting refresh endpoints.
- Tracking activation through the frontend; pilot activation remains an operational step.
- Editing unmatched payments or manually attributing them.
- Refund and net-payment endpoints.
- Campaign or ad breakdowns.
