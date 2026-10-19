import {
  reportingSourcesFixture,
  connectionFixture,
  dashboardFixture,
  paymentIssuesFixture,
  mockAssets,
  mockDataset,
  mockContext,
  mockMarker,
  type MockScenario,
} from "./fixtures.ts";

import { validRange, rangeQuery } from "../src/dates.ts";

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: {
      "Content-Type": "application/json",
      "X-Mithril-Mock": mockMarker,
    },
  });
}
function failure(status: number, code: string) {
  return json(
    {
      error: {
        code,
        message: "The mock request could not be completed.",
        request_id: "mock-request",
      },
    },
    status,
  );
}

export function createMockApi(scenario: MockScenario = "current") {
  const connections = connectionFixture(scenario);
  let pageFailureRemaining = scenario === "page-error";
  let setupFailureRemaining = scenario === "delivery-authorization";
  let providerFailureRemaining = scenario === "provider-unavailable";
  return async (request: Request): Promise<Response> => {
    const url = new URL(request.url);
    if (!request.headers.get("Authorization")?.startsWith("Bearer "))
      return failure(401, "unauthenticated");
    const route = `${request.method} ${url.pathname}`;
    if (route === "GET /api/v1/me") return json(mockContext);
    if (route === "GET /api/v1/reporting/sources")
      return json(reportingSourcesFixture());
    if (route === "GET /api/v1/connections") {
      return json(
        scenario === "malformed-response"
          ? { square: { status: "unexpected" } }
          : connections,
      );
    }
    if (
      route === "GET /api/v1/dashboard" ||
      route === "GET /api/v1/payment-issues"
    ) {
      const range = {
        start_date:
          url.searchParams.get("start_date") ??
          (route === "GET /api/v1/dashboard" ? "2026-07-01" : ""),
        end_date:
          url.searchParams.get("end_date") ??
          (route === "GET /api/v1/dashboard" ? "2026-09-30" : ""),
      };
      const dashboard = route === "GET /api/v1/dashboard";
      if (!validRange(range))
        return failure(
          400,
          dashboard ? "invalid_date_range" : "invalid_request",
        );
      if (scenario === "malformed-response") return json({ unexpected: true });
      if (dashboard) return json(dashboardFixture(range, scenario));
      const category = url.searchParams.get("category");
      const limit = Number(url.searchParams.get("limit") ?? 50);
      if (
        (category !== "unmatched" && category !== "delivery_attention") ||
        !Number.isInteger(limit) ||
        limit < 1 ||
        limit > 100
      )
        return failure(400, "invalid_request");
      const cursor = url.searchParams.get("cursor");
      const prefix = `${rangeQuery(range)}:${category}:`;
      let offset = 0;
      if (cursor !== null) {
        if (
          !cursor.startsWith(prefix) ||
          !/^\d+$/.test(cursor.slice(prefix.length))
        )
          return failure(400, "invalid_request");
        offset = Number(cursor.slice(prefix.length));
        if (pageFailureRemaining) {
          pageFailureRemaining = false;
          return failure(503, "service_unavailable");
        }
      }
      const rows = paymentIssuesFixture(range, category, scenario);
      if (!Number.isSafeInteger(offset) || offset > rows.length)
        return failure(400, "invalid_request");
      const issues = rows.slice(offset, offset + Math.min(limit, 5));
      const next = offset + issues.length;
      return json({
        issues,
        next_cursor: next < rows.length ? `${prefix}${next}` : null,
      });
    }
    let provider: "square" | "meta" | null = null;
    if (route === "POST /api/v1/connections/square/authorize")
      provider = "square";
    if (route === "POST /api/v1/connections/meta/authorize") provider = "meta";
    if (provider) {
      let body: unknown;
      try {
        body = await request.json();
      } catch {
        return failure(400, "invalid_request");
      }
      if (
        !body ||
        typeof body !== "object" ||
        Array.isArray(body) ||
        Object.keys(body).length
      )
        return failure(400, "invalid_request");
      if (providerFailureRemaining) {
        providerFailureRemaining = false;
        return failure(503, "provider_unavailable");
      }
      if (provider === "square") {
        connections.square.status = "connected";
        connections.square.merchant_name = "Pineapple Carpet Cleaning";
      } else {
        connections.meta.status = "selection_required";
        connections.meta.ad_account = null;
        connections.meta.dataset = null;
      }
      const result = provider === "square" ? "connected" : "authorized";
      return json({
        authorization_url: `${url.origin}/connections?provider=${provider}&result=${result}`,
      });
    }
    if (route === "GET /api/v1/connections/meta/assets") {
      if (
        ![
          "selection_required",
          "delivery_authorization_required",
          "connected",
        ].includes(connections.meta.status)
      )
        return failure(409, "connection_not_ready");
      return json(
        scenario === "empty-assets"
          ? { ad_accounts: [] }
          : scenario === "single-account"
            ? { ad_accounts: [mockAssets.ad_accounts[0]] }
            : mockAssets,
      );
    }
    if (route === "PUT /api/v1/connections/meta/selection") {
      if (
        ![
          "selection_required",
          "delivery_authorization_required",
          "connected",
        ].includes(connections.meta.status)
      )
        return failure(409, "connection_not_ready");
      let body: unknown;
      try {
        body = await request.json();
      } catch {
        return failure(400, "invalid_request");
      }
      if (
        !body ||
        typeof body !== "object" ||
        !("ad_account_id" in body) ||
        typeof body.ad_account_id !== "string" ||
        !body.ad_account_id ||
        Object.keys(body).length !== 1
      )
        return failure(400, "invalid_request");
      const account = mockAssets.ad_accounts.find(
        (asset) => asset.id === body.ad_account_id,
      );
      const dataset = mockDataset;
      if (!account || scenario === "empty-assets")
        return failure(409, "asset_unavailable");
      if (setupFailureRemaining) {
        setupFailureRemaining = false;
        return failure(503, "provider_unavailable");
      }
      connections.meta.status = "connected";
      connections.meta.ad_account = account;
      connections.meta.dataset = dataset;
      return json({ status: "connected", ad_account: account, dataset });
    }
    return failure(404, "not_found");
  };
}
