import { Effect, Either } from "effect";
import { describe, expect, it, vi } from "vitest";
import { makeConnectionsApi } from "./ConnectionsApi";
import { connectedResponse, errorResponse, jsonResponse } from "../test/http";
import type { Fetch } from "./http";

describe("Connections API HTTP contract", () => {
  it("reads the approved context with a bearer token and decodes its values", async () => {
    const fetcher = vi.fn<Fetch>(async () => jsonResponse(connectedResponse()));
    const result = await Effect.runPromise(
      makeConnectionsApi(fetcher).get("session-token"),
    );
    expect(result.square.merchant_name).toBe("Pineapple Carpet Cleaning");
    expect(fetcher).toHaveBeenCalledWith("/api/v1/connections", {
      headers: { Authorization: "Bearer session-token" },
    });
  });
  it.each(["square", "meta"] as const)(
    "posts empty JSON to authorize %s",
    async (provider) => {
      const fetcher = vi.fn<Fetch>(async () =>
        jsonResponse({
          authorization_url: "https://provider.example/authorize?state=opaque",
        }),
      );
      const result = await Effect.runPromise(
        makeConnectionsApi(fetcher).authorize(provider, "session-token"),
      );
      expect(result.authorization_url).toBe(
        "https://provider.example/authorize?state=opaque",
      );
      expect(fetcher).toHaveBeenCalledWith(
        `/api/v1/connections/${provider}/authorize`,
        {
          method: "POST",
          body: "{}",
          headers: {
            Authorization: "Bearer session-token",
            "Content-Type": "application/json",
          },
        },
      );
    },
  );
  it("reads accounts without a dataset list and writes only the selected account ID", async () => {
    const { meta } = connectedResponse();
    const fetcher = vi
      .fn<Fetch>()
      .mockResolvedValueOnce(
        jsonResponse({
          ad_accounts: [meta.ad_account],
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse({
          status: "connected",
          ad_account: meta.ad_account,
          dataset: meta.dataset,
        }),
      );
    const api = makeConnectionsApi(fetcher);
    expect(
      (await Effect.runPromise(api.assets("token"))).ad_accounts[0].id,
    ).toBe("act_123");
    await Effect.runPromise(api.select({ ad_account_id: "act_123" }, "token"));
    expect(fetcher).toHaveBeenLastCalledWith(
      "/api/v1/connections/meta/selection",
      {
        method: "PUT",
        body: JSON.stringify({ ad_account_id: "act_123" }),
        headers: {
          Authorization: "Bearer token",
          "Content-Type": "application/json",
        },
      },
    );
  });
  it.each([
    [401, "unauthenticated", "Unauthenticated"],
    [403, "forbidden", "Forbidden"],
    [503, "service_unavailable", "ServiceUnavailable"],
    [503, "provider_unavailable", "ProviderUnavailable"],
    [400, "invalid_request", "InvalidRequest"],
    [409, "connection_not_ready", "ConnectionNotReady"],
    [409, "asset_unavailable", "AssetUnavailable"],
    [500, "internal_error", "UnexpectedResponse"],
    [503, "unauthenticated", "UnexpectedResponse"],
    [409, "unknown", "UnexpectedResponse"],
  ])("decodes %s %s as %s", async (status, code, expected) => {
    const result = await Effect.runPromise(
      Effect.either(
        makeConnectionsApi(async () =>
          errorResponse(Number(status), String(code)),
        ).get("token"),
      ),
    );
    expect(Either.isLeft(result) && result.left._tag).toBe(expected);
  });
  it.each([
    {
      ...connectedResponse(),
      square: {
        ...connectedResponse().square,
        status: "delivery_authorization_required",
      },
    },
    {
      ...connectedResponse(),
      square: { ...connectedResponse().square, status: "selection_required" },
    },
    {
      ...connectedResponse(),
      square: { ...connectedResponse().square, sync_status: "unknown" },
    },
    {
      ...connectedResponse(),
      meta: { ...connectedResponse().meta, status: "unknown" },
    },
    {
      ...connectedResponse(),
      square: {
        ...connectedResponse().square,
        last_synced_at: "2026-02-30T19:00:00Z",
      },
    },
    {
      ...connectedResponse(),
      tracking: { status: "inactive", started_at: "2026-10-01T16:00:00Z" },
    },
    { square: {} },
  ])("rejects a malformed connection response", async (body) => {
    const result = await Effect.runPromise(
      Effect.either(
        makeConnectionsApi(async () => jsonResponse(body)).get("token"),
      ),
    );
    expect(Either.isLeft(result) && result.left._tag).toBe(
      "UnexpectedResponse",
    );
  });
  it.each([
    "javascript:alert(1)",
    "https://user:secret@example.com",
    "not a URL",
  ])("rejects unsafe authorization URL %s", async (url) => {
    const result = await Effect.runPromise(
      Effect.either(
        makeConnectionsApi(async () =>
          jsonResponse({ authorization_url: url }),
        ).authorize("meta", "token"),
      ),
    );
    expect(Either.isLeft(result) && result.left._tag).toBe(
      "UnexpectedResponse",
    );
  });
  it("treats invalid JSON, invalid error envelopes, and transport failures safely", async () => {
    for (const response of [
      new Response("<html>error</html>"),
      jsonResponse({ error: "raw error" }, 503),
    ]) {
      const result = await Effect.runPromise(
        Effect.either(makeConnectionsApi(async () => response).get("token")),
      );
      expect(Either.isLeft(result) && result.left._tag).toBe(
        "UnexpectedResponse",
      );
    }
    const result = await Effect.runPromise(
      Effect.either(
        makeConnectionsApi(async () => {
          throw new Error("offline");
        }).get("token"),
      ),
    );
    expect(Either.isLeft(result) && result.left._tag).toBe(
      "ServiceUnavailable",
    );
  });
  it("passes cancellation to the HTTP boundary", async () => {
    const controller = new AbortController();
    const fetcher = vi.fn<Fetch>(async (_input, init) => {
      controller.abort();
      expect(init?.signal?.aborted).toBe(true);
      throw new DOMException("Aborted", "AbortError");
    });
    await Effect.runPromise(
      Effect.either(
        makeConnectionsApi(fetcher).get("token", controller.signal),
      ),
    );
    expect(fetcher).toHaveBeenCalledOnce();
  });
});
