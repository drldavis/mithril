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
    ).toEqual({ ad_accounts: [] });
    expect(
      (await respond(request("/api/v1/connections/meta/selection", "PUT", {})))
        .status,
    ).toBe(400);
    expect(
      (
        await respond(
          request("/api/v1/connections/meta/selection", "PUT", {
            ad_account_id: "missing",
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

describe("Development reporting HTTP boundary", () => {
  const range = "start_date=2026-09-01&end_date=2026-09-30";
  it("matches documented totals and paginates matching unmatched money", async () => {
    const respond = createMockApi();
    const summary = await (
      await respond(request(`/api/v1/dashboard?${range}`))
    ).json();
    expect(summary.meta.spend).toEqual({
      amount_minor: 240000,
      currency: "USD",
    });
    expect(summary.meta.roas).toBe(3.25);
    expect(summary.square.coverage_percent).toBe(85.95);
    let cursor: string | null = null;
    const issues: {
      id: string;
      amount: { amount_minor: number };
      completed_at: string;
    }[] = [];
    do {
      const params = new URLSearchParams(
        `${range}&category=unmatched&limit=50`,
      );
      if (cursor) params.set("cursor", cursor);
      const page = await (
        await respond(request(`/api/v1/payment-issues?${params}`))
      ).json();
      issues.push(...page.issues);
      cursor = page.next_cursor;
    } while (cursor);
    expect(issues).toHaveLength(summary.square.unmatched_payment_count);
    expect(new Set(issues.map((row) => row.id)).size).toBe(10);
    expect(issues.reduce((sum, row) => sum + row.amount.amount_minor, 0)).toBe(
      summary.square.unmatched_payment_value.amount_minor,
    );
    expect(
      issues.every(
        (row) =>
          row.completed_at >= "2026-09-01" && row.completed_at < "2026-10-01",
      ),
    ).toBe(true);
  });
  it("honors changed dates, limits, categories, and rejects invalid cursors", async () => {
    const respond = createMockApi("delivery-attention");
    const dates = "start_date=2026-12-31&end_date=2027-01-01";
    const page = await (
      await respond(
        request(
          `/api/v1/payment-issues?${dates}&category=delivery_attention&limit=1`,
        ),
      )
    ).json();
    expect(page.issues).toHaveLength(1);
    expect(page.issues[0].category).toBe("delivery_attention");
    expect(page.issues[0].completed_at).toBe("2026-12-31T21:05:00Z");
    expect(
      (
        await respond(
          request(
            `/api/v1/payment-issues?${range}&category=delivery_attention&cursor=${encodeURIComponent(page.next_cursor)}`,
          ),
        )
      ).status,
    ).toBe(400);
    for (const query of [
      "category=all",
      "category=unmatched&limit=0",
      "category=unmatched&cursor=garbage",
    ])
      expect(
        (await respond(request(`/api/v1/payment-issues?${range}&${query}`)))
          .status,
      ).toBe(400);
    expect(
      (
        await respond(
          request(
            "/api/v1/dashboard?start_date=2026-02-30&end_date=2026-03-01",
          ),
        )
      ).status,
    ).toBe(400);
  });
  it("recovers a deterministic later-page error and resets with a new dispatcher", async () => {
    for (let reset = 0; reset < 2; reset++) {
      const respond = createMockApi("page-error");
      const url = `/api/v1/payment-issues?${range}&category=unmatched`;
      const first = await (await respond(request(url))).json();
      const next = `${url}&cursor=${encodeURIComponent(first.next_cursor)}`;
      expect((await respond(request(next))).status).toBe(503);
      const second = await (await respond(request(next))).json();
      expect(second.issues).toHaveLength(5);
      expect(second.next_cursor).toBeNull();
    }
  });
});
