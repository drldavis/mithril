import { describe, expect, it } from "vitest";
import { createMockApi } from "./api";

function request(path: string, method = "GET", body?: unknown) {
  return new Request(`http://localhost:5187${path}`, {
    method,
    headers: {
      Authorization: "Bearer synthetic-test-token",
      "Content-Type": "application/json",
    },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
}
describe("Development HTTP boundary", () => {
  it("requires bearer auth and never echoes its token", async () => {
    const respond = createMockApi();
    expect(
      (await respond(new Request("http://localhost/api/v1/me"))).status,
    ).toBe(401);
    const response = await respond(request("/api/v1/me"));
    expect(response.status).toBe(200);
    expect(await response.text()).not.toContain("synthetic-test-token");
  });
  it("simulates setup through the documented requests and redirects", async () => {
    const respond = createMockApi("setup");
    expect(
      (await (await respond(request("/api/v1/connections"))).json()).square
        .status,
    ).toBe("disconnected");
    for (const provider of ["square", "meta"]) {
      const response = await respond(
        request(`/api/v1/connections/${provider}/authorize`, "POST", {}),
      );
      expect((await response.json()).authorization_url).toBe(
        `http://localhost:5187/connections?provider=${provider}&result=${provider === "square" ? "connected" : "authorized"}`,
      );
    }
    const assets = await (
      await respond(request("/api/v1/connections/meta/assets"))
    ).json();
    const body = {
      ad_account_id: assets.ad_accounts[0].id,
      dataset_id: assets.datasets[0].id,
    };
    const first = await (
      await respond(request("/api/v1/connections/meta/selection", "PUT", body))
    ).json();
    const second = await (
      await respond(request("/api/v1/connections/meta/selection", "PUT", body))
    ).json();
    expect(first).toEqual(second);
    expect(first.status).toBe("connected");
    expect(
      (await (await respond(request("/api/v1/connections"))).json()).meta
        .ad_account.id,
    ).toBe(body.ad_account_id);
    expect(
      (
        await (
          await createMockApi("setup")(request("/api/v1/connections"))
        ).json()
      ).meta.status,
    ).toBe("disconnected");
  });
  it("returns documented conflicts and empty choices", async () => {
    expect(
      (
        await createMockApi("reauthorization")(
          request("/api/v1/connections/meta/assets"),
        )
      ).status,
    ).toBe(409);
    const respond = createMockApi("empty-assets");
    expect(
      await (await respond(request("/api/v1/connections/meta/assets"))).json(),
    ).toEqual({ ad_accounts: [], datasets: [] });
    expect(
      (await respond(request("/api/v1/connections/meta/selection", "PUT", {})))
        .status,
    ).toBe(400);
    expect(
      (
        await respond(
          request("/api/v1/connections/meta/selection", "PUT", {
            ad_account_id: "missing",
            dataset_id: "456",
          }),
        )
      ).status,
    ).toBe(409);
  });
  it("recovers a deterministic temporary provider failure on retry", async () => {
    const respond = createMockApi("provider-unavailable");
    expect(
      (
        await respond(
          request("/api/v1/connections/square/authorize", "POST", {}),
        )
      ).status,
    ).toBe(503);
    expect(
      (
        await respond(
          request("/api/v1/connections/square/authorize", "POST", {}),
        )
      ).status,
    ).toBe(200);
  });
});
