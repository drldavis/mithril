import { vi } from "vitest";
import type { ClerkSession } from "../auth/ClerkSession";
import type { Fetch } from "../api/http";
import { createMockApi } from "../../mocks/api";
import type { MockScenario } from "../../mocks/fixtures";

export function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
export function errorResponse(status: number, code: string) {
  return jsonResponse(
    {
      error: {
        code,
        message: "Safe server message",
        request_id: "request-test",
      },
    },
    status,
  );
}
export function deferredResponse() {
  let resolve!: (response: Response) => void;
  const promise = new Promise<Response>((complete) => {
    resolve = complete;
  });
  return { promise, resolve };
}
export function testSession(
  overrides: Partial<ClerkSession> = {},
): ClerkSession {
  return {
    identityKey: "session-test:org-test",
    isLoaded: true,
    isSignedIn: true,
    organizationAccess: "ready",
    getToken: vi.fn(async () => "test-clerk-token"),
    signOut: vi.fn(async () => undefined),
    ...overrides,
  };
}
export function mockFetcher(scenario: MockScenario = "current"): Fetch {
  const respond = createMockApi(scenario);
  return (input, init) =>
    respond(new Request(new URL(String(input), window.location.origin), init));
}

// An independent example from docs/api.md, not derived from the development fixture generator.
export function connectedResponse() {
  return {
    square: {
      status: "connected",
      merchant_name: "Pineapple Carpet Cleaning",
      last_synced_at: "2026-10-02T19:00:00Z",
      sync_status: "current",
    },
    meta: {
      status: "connected",
      ad_account: {
        id: "act_123",
        name: "Pineapple Ads",
        currency: "USD",
        timezone: "America/Denver",
      },
      dataset: { id: "456", name: "Flywheel Purchases" },
      last_reported_at: "2026-10-02T18:30:00Z",
      reporting_status: "current",
    },
    tracking: { status: "active", started_at: "2026-10-01T16:00:00Z" },
  };
}

export function dashboardResponse() {
  return {
    date_range: {
      start_date: "2026-09-01",
      end_date: "2026-09-30",
      timezone: "America/Denver",
    },
    meta: {
      status: "current",
      spend: { amount_minor: 240000, currency: "USD" },
      attributed_revenue: { amount_minor: 780000, currency: "USD" },
      roas: 3.25,
      last_refreshed_at: "2026-10-02T18:30:00Z",
      attribution_setting: "7-day click, 1-day view",
      reporting_date_basis: "impression",
    },
    square: {
      status: "current",
      completed_payment_value: { amount_minor: 925000, currency: "USD" },
      sent_payment_value: { amount_minor: 795000, currency: "USD" },
      coverage_percent: 85.95,
      sent_payment_count: 64,
      unmatched_payment_count: 10,
      unmatched_payment_value: { amount_minor: 130000, currency: "USD" },
      delivery_attention_count: 0,
      last_synced_at: "2026-10-02T19:00:00Z",
    },
  };
}

export function sourcesResponse() {
  return {
    timezone: null,
    currency: "USD",
    square: {
      status: "not_started",
      payments_checked_through: null,
      reason: "square_connection_required",
    },
    leads: {
      latest_import: null,
      last_successful_import_at: null,
      uploaded_periods: [],
    },
    spend: {
      latest_import: null,
      last_successful_import_at: null,
      uploaded_periods: [],
    },
  };
}
export function previewResponse() {
  return {
    ready: true,
    preview_token: "sealed-review",
    expires_at: "2026-10-10T21:00:00Z",
    kind: "leads",
    timezone: "America/Denver",
    currency: "USD",
    required_fields: [],
    files: [
      {
        file_index: 0,
        filename: "leads.csv",
        row_count: 2,
        start_date: "2026-09-01",
        end_date: "2026-09-30",
        period_source: "provided",
        errors: [],
        warnings: [],
      },
    ],
    summary: {
      new_records: 2,
      updated_records: 0,
      unchanged_records: 0,
      excluded_records: 0,
      excluded_by_reason: {},
    },
  };
}
export function importResponse(status = "succeeded") {
  return {
    id: "import-one",
    kind: "leads",
    status,
    submitted_at: "2026-10-10T20:00:00Z",
    completed_at:
      status === "queued" || status === "processing"
        ? null
        : "2026-10-10T20:01:00Z",
    files: previewResponse().files,
    summary: previewResponse().summary,
    failure: null,
  };
}
