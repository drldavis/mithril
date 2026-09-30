import {
  connectionFixture,
  mockAssets,
  mockContext,
  mockMarker,
  type MockScenario,
} from "./fixtures.ts";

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
  let providerFailureRemaining = scenario === "provider-unavailable";
  return async (request: Request): Promise<Response> => {
    const url = new URL(request.url);
    if (!request.headers.get("Authorization")?.startsWith("Bearer "))
      return failure(401, "unauthenticated");
    const route = `${request.method} ${url.pathname}`;
    if (route === "GET /api/v1/me") return json(mockContext);
    if (route === "GET /api/v1/connections") {
      return json(
        scenario === "malformed-response"
          ? { square: { status: "unexpected" } }
          : connections,
      );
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
      }
      const result = provider === "square" ? "connected" : "authorized";
      return json({
        authorization_url: `${url.origin}/connections?provider=${provider}&result=${result}`,
      });
    }
    if (route === "GET /api/v1/connections/meta/assets") {
      if (
        !["selection_required", "connected"].includes(connections.meta.status)
      )
        return failure(409, "connection_not_ready");
      return json(
        scenario === "empty-assets"
          ? { ad_accounts: [], datasets: [] }
          : mockAssets,
      );
    }
    if (route === "PUT /api/v1/connections/meta/selection") {
      if (
        !["selection_required", "connected"].includes(connections.meta.status)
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
        !("dataset_id" in body) ||
        typeof body.ad_account_id !== "string" ||
        typeof body.dataset_id !== "string" ||
        !body.ad_account_id ||
        !body.dataset_id
      )
        return failure(400, "invalid_request");
      const account = mockAssets.ad_accounts.find(
        (asset) => asset.id === body.ad_account_id,
      );
      const dataset = mockAssets.datasets.find(
        (asset) => asset.id === body.dataset_id,
      );
      if (!account || !dataset || scenario === "empty-assets")
        return failure(409, "asset_unavailable");
      connections.meta.status = "connected";
      connections.meta.ad_account = account;
      connections.meta.dataset = dataset;
      return json({ status: "connected", ad_account: account, dataset });
    }
    return failure(404, "not_found");
  };
}
