import type { Dashboard } from "../src/api/dashboardSchemas.ts";
import type {
  IssueCategory,
  PaymentIssue,
} from "../src/api/paymentIssueSchemas.ts";
import { offsetDate, type DateRange } from "../src/dates.ts";
export const mockMarker = "MITHRIL_DEVELOPMENT_HTTP_FIXTURES";
export const scenarios = [
  "current",
  "setup",
  "reauthorization",
  "empty-assets",
  "single-account",
  "delivery-authorization",
  "provider-unavailable",
  "malformed-response",
  "stale",
  "square-stale",
  "partial-unavailable",
  "square-unavailable",
  "unavailable",
  "zero-spend",
  "empty",
  "delivery-attention",
  "page-error",
] as const;
export type MockScenario = (typeof scenarios)[number];

export const mockContext = {
  user: { id: "fd54e220-0a66-46f0-8c5e-027a3bb0b8e5" },
  tenant: {
    id: "b7e74a9b-392f-43d8-8659-181105614297",
    name: "Pineapple Carpet Cleaning",
  },
};
export const mockAssets = {
  ad_accounts: [
    {
      id: "act_123",
      name: "Pineapple Ads",
      currency: "USD",
      timezone: "America/Denver",
    },
    {
      id: "act_789",
      name: "Pineapple Local Ads",
      currency: "USD",
      timezone: "America/Denver",
    },
  ],
};
export const mockDataset = { id: "456", name: "Flywheel Purchases" };
export function connectionFixture(scenario: MockScenario) {
  const connected = ![
    "setup",
    "reauthorization",
    "empty-assets",
    "provider-unavailable",
  ].includes(scenario);
  let status = "disconnected";
  if (connected) status = "connected";
  if (scenario === "reauthorization") status = "needs_reauthorization";
  return {
    square: {
      status,
      merchant_name: connected ? "Pineapple Carpet Cleaning" : null,
      last_synced_at: connected ? "2026-09-24T19:00:00Z" : null,
      sync_status: connected ? "current" : "not_started",
    },
    meta: {
      status:
        scenario === "delivery-authorization"
          ? "delivery_authorization_required"
          : ["empty-assets", "single-account"].includes(scenario)
            ? "selection_required"
            : status,
      ad_account: connected ? mockAssets.ad_accounts[0] : null,
      dataset: connected ? mockDataset : null,
      last_reported_at: connected ? "2026-09-24T18:30:00Z" : null,
      reporting_status: connected ? "current" : "not_started",
    },
    tracking: {
      status: connected ? "active" : "inactive",
      started_at: connected ? "2026-09-01T16:00:00Z" : null,
    },
  };
}

// Fixtures enter the application exclusively through the HTTP dispatcher.
export function dashboardFixture(
  range: DateRange,
  scenario: MockScenario,
): Dashboard {
  const unavailable = [
    "setup",
    "unavailable",
    "square-unavailable",
    "reauthorization",
  ].includes(scenario);
  const stale = ["stale", "square-stale"].includes(scenario);
  const empty = scenario === "empty";
  const status = stale ? "stale" : "current";
  const reason = stale ? "square_refresh_failed" : null;
  return {
    label: "Results for uploaded leads",
    date_range: { ...range, timezone: "America/Denver" },
    actual_date_range: range,
    lead_uploaded_periods: unavailable ? [] : [range],
    spend_uploaded_periods: scenario === "partial-unavailable" ? [] : [range],
    payments_checked_through: unavailable ? null : "2026-10-02T19:00:00Z",
    results_updated_at: unavailable ? null : "2026-10-02T19:00:00Z",
    leads: unavailable
      ? {
          status: "unavailable",
          reason: "not_uploaded",
          verified_count: null,
          converted_count: null,
          conversion_rate: null,
          unverified_submission_count: null,
          unverified_reasons: {},
        }
      : {
          status,
          reason,
          verified_count: empty ? 0 : 20,
          converted_count: empty ? 0 : 5,
          conversion_rate: empty ? null : 0.25,
          unverified_submission_count: empty ? 0 : 2,
          unverified_reasons: { missing_contact: empty ? 0 : 2 },
        },
    spend:
      scenario === "partial-unavailable"
        ? { status: "unavailable", reason: "not_uploaded", money: null }
        : {
            status: "current",
            reason: null,
            money: {
              amount_minor: empty || scenario === "zero-spend" ? 0 : 240000,
              currency: "USD",
            },
          },
    revenue: unavailable
      ? { status: "unavailable", reason: "not_uploaded", money: null }
      : {
          status,
          reason,
          money: { amount_minor: empty ? 0 : 780000, currency: "USD" },
        },
    notes: [
      "Earlier customer payments outside available Square history may not be known.",
    ],
  };
}
export function reportingSourcesFixture() {
  return {
    timezone: "America/Denver",
    currency: "USD",
    square: {
      status: "current",
      payments_checked_through: "2026-10-02T19:00:00Z",
      reason: null,
    },
    leads: {
      latest_import: null,
      last_successful_import_at: "2026-10-02T18:00:00Z",
      uploaded_periods: [{ start_date: "2026-09-01", end_date: "2026-09-30" }],
    },
    spend: {
      latest_import: null,
      last_successful_import_at: null,
      uploaded_periods: [],
    },
  };
}
export function paymentIssuesFixture(
  range: DateRange,
  category: IssueCategory,
  scenario: MockScenario,
): PaymentIssue[] {
  const count =
    scenario === "empty" || scenario === "unavailable"
      ? 0
      : category === "unmatched"
        ? 10
        : scenario === "delivery-attention"
          ? 3
          : 0;
  const unit = 13000;
  const days =
    (Date.parse(`${range.end_date}T12:00:00Z`) -
      Date.parse(`${range.start_date}T12:00:00Z`)) /
      86400000 +
    1;
  return Array.from({ length: count }, (_, index) => {
    const payment = {
      id: `mock-${category}-${index + 1}`,
      completed_at: `${offsetDate(range.start_date, index % days)}T21:05:00Z`,
      amount: { amount_minor: unit, currency: "USD" },
    };
    return category === "unmatched"
      ? {
          ...payment,
          category,
          reason:
            index % 2 ? "customer_not_linked" : "no_usable_customer_identifier",
        }
      : {
          ...payment,
          category,
          reason: index % 2 ? "delivery_failed" : "delivery_outcome_unknown",
        };
  });
}
