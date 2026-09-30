export const mockMarker = "MITHRIL_DEVELOPMENT_HTTP_FIXTURES";
export const scenarios = [
  "current",
  "setup",
  "reauthorization",
  "empty-assets",
  "provider-unavailable",
  "malformed-response",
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
  ],
  datasets: [{ id: "456", name: "Pineapple Dataset" }],
};
export function connectionFixture(scenario: MockScenario) {
  const connected = scenario === "current" || scenario === "malformed-response";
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
      status: scenario === "empty-assets" ? "selection_required" : status,
      ad_account: connected ? mockAssets.ad_accounts[0] : null,
      dataset: connected ? mockAssets.datasets[0] : null,
      last_reported_at: connected ? "2026-09-24T18:30:00Z" : null,
      reporting_status: connected ? "current" : "not_started",
    },
    tracking: {
      status: connected ? "active" : "inactive",
      started_at: connected ? "2026-09-01T16:00:00Z" : null,
    },
  };
}
