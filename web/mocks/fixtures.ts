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
  const days =
    (Date.parse(`${range.end_date}T12:00:00Z`) -
      Date.parse(`${range.start_date}T12:00:00Z`)) /
      86400000 +
    1;
  const unit = Math.round((13000 * days) / 30);
  const empty = scenario === "empty";
  const sent = empty ? 0 : Math.round((795000 * days) / 30);
  const unmatched = empty ? 0 : unit * 10;
  const attention = scenario === "delivery-attention" ? 3 : 0;
  const completed = sent + unmatched + attention * unit;
  const money = (amount_minor: number) => ({ amount_minor, currency: "USD" });
  const metaUnavailable = [
    "setup",
    "reauthorization",
    "empty-assets",
    "partial-unavailable",
    "unavailable",
  ].includes(scenario);
  const squareUnavailable = [
    "setup",
    "reauthorization",
    "square-unavailable",
    "unavailable",
  ].includes(scenario);
  const spend =
    empty || scenario === "zero-spend" ? 0 : Math.round((240000 * days) / 30);
  const revenue = empty ? 0 : Math.round((780000 * days) / 30);
  const metaContext = {
    attribution_setting: "7-day click, 1-day view",
    reporting_date_basis: "impression",
  };
  return {
    date_range: { ...range, timezone: "America/Denver" },
    meta: metaUnavailable
      ? {
          status: "unavailable",
          spend: null,
          attributed_revenue: null,
          roas: null,
          last_refreshed_at: null,
          ...metaContext,
        }
      : {
          status: scenario === "stale" ? "stale" : "current",
          spend: money(spend),
          attributed_revenue: money(revenue),
          roas: spend === 0 ? null : revenue / spend,
          last_refreshed_at: `${range.end_date}T18:30:00Z`,
          ...metaContext,
        },
    square: squareUnavailable
      ? {
          status: "unavailable",
          completed_payment_value: null,
          sent_payment_value: null,
          coverage_percent: null,
          sent_payment_count: null,
          unmatched_payment_count: null,
          unmatched_payment_value: null,
          delivery_attention_count: null,
          last_synced_at: null,
        }
      : {
          status: scenario === "square-stale" ? "stale" : "current",
          completed_payment_value: money(completed),
          sent_payment_value: money(sent),
          coverage_percent:
            completed === 0
              ? null
              : Math.round((sent / completed) * 10000) / 100,
          sent_payment_count: empty ? 0 : 64,
          unmatched_payment_count: empty ? 0 : 10,
          unmatched_payment_value: money(unmatched),
          delivery_attention_count: attention,
          last_synced_at: `${range.end_date}T19:00:00Z`,
        },
  };
}
export function paymentIssuesFixture(
  range: DateRange,
  category: IssueCategory,
  scenario: MockScenario,
): PaymentIssue[] {
  const summary = dashboardFixture(range, scenario).square;
  const count =
    (category === "unmatched"
      ? summary.unmatched_payment_count
      : summary.delivery_attention_count) ?? 0;
  const unit = (summary.unmatched_payment_value?.amount_minor ?? 0) / 10;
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
