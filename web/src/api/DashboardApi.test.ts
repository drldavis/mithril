import { Effect, Either } from "effect";
import { describe, expect, it, vi } from "vitest";
import { makeDashboardApi } from "./DashboardApi";
import { dashboardResponse, errorResponse, jsonResponse } from "../test/http";
import type { Fetch } from "./http";
const range = { start_date: "2026-09-01", end_date: "2026-09-30" };
describe("Uploaded report contract", () => {
  it("leaves default dates to the server and sends explicit dates unchanged", async () => {
    const fetcher = vi.fn<Fetch>(async () => jsonResponse(dashboardResponse()));
    const api = makeDashboardApi(fetcher);
    expect(await Effect.runPromise(api.get(null, "token"))).toEqual(
      dashboardResponse(),
    );
    expect(fetcher.mock.calls[0][0]).toBe("/api/v1/dashboard");
    await Effect.runPromise(api.get(range, "new-token"));
    expect(fetcher.mock.calls[1]).toEqual([
      "/api/v1/dashboard?start_date=2026-09-01&end_date=2026-09-30",
      { headers: { Authorization: "Bearer new-token" } },
    ]);
  });
  it.each([
    "date",
    "reversed dates",
    "count",
    "rate",
    "currency",
    "negative spend",
    "unavailable",
  ])("rejects malformed %s", async (kind) => {
    const body = dashboardResponse();
    if (kind === "date") body.date_range.start_date = "2026-02-30";
    if (kind === "reversed dates") body.date_range.start_date = "2026-10-01";
    if (kind === "negative spend") body.spend.money.amount_minor = -1;
    if (kind === "count") body.leads.converted_count = -1;
    if (kind === "rate") body.leads.conversion_rate = 2;
    if (kind === "currency") body.spend.money.currency = "CAD";
    if (kind === "unavailable") body.leads.status = "unavailable";
    const result = await Effect.runPromise(
      Effect.either(
        makeDashboardApi(async () => jsonResponse(body)).get(null, "t"),
      ),
    );
    expect(Either.isLeft(result) && result.left._tag).toBe(
      "UnexpectedResponse",
    );
  });
  it.each([
    [401, "unauthenticated", "Unauthenticated"],
    [403, "forbidden", "Forbidden"],
    [400, "invalid_date_range", "InvalidDateRange"],
    [503, "service_unavailable", "ServiceUnavailable"],
  ])("maps %s failures", async (status, code, tag) => {
    const result = await Effect.runPromise(
      Effect.either(
        makeDashboardApi(async () =>
          errorResponse(Number(status), String(code)),
        ).get(null, "t"),
      ),
    );
    expect(Either.isLeft(result) && result.left._tag).toBe(tag);
  });
});
