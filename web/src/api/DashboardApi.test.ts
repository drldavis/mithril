import { Effect, Either } from "effect";
import { describe, expect, it, vi } from "vitest";
import { makeDashboardApi } from "./DashboardApi";
import { dashboardResponse, errorResponse, jsonResponse } from "../test/http";
import type { Fetch } from "./http";
const range = { start_date: "2026-09-01", end_date: "2026-09-30" };
describe("Dashboard HTTP contract", () => {
  it("requests inclusive dates with a fresh bearer token and decodes the documented values", async () => {
    const fetcher = vi.fn<Fetch>(async () => jsonResponse(dashboardResponse()));
    expect(
      await Effect.runPromise(
        makeDashboardApi(fetcher).get(range, "current-token"),
      ),
    ).toEqual(dashboardResponse());
    expect(fetcher).toHaveBeenCalledWith(
      "/api/v1/dashboard?start_date=2026-09-01&end_date=2026-09-30",
      { headers: { Authorization: "Bearer current-token" } },
    );
  });
  it.each([
    [
      "impossible date",
      (body: ReturnType<typeof dashboardResponse>) => {
        body.date_range.start_date = "2026-02-30";
      },
    ],
    [
      "reversed dates",
      (body: ReturnType<typeof dashboardResponse>) => {
        body.date_range.start_date = "2026-10-01";
      },
    ],
    [
      "unknown status",
      (body: ReturnType<typeof dashboardResponse>) => {
        body.meta.status = "loading";
      },
    ],
    [
      "fractional minor units",
      (body: ReturnType<typeof dashboardResponse>) => {
        body.meta.spend.amount_minor = 1.5;
      },
    ],
    [
      "unsafe count",
      (body: ReturnType<typeof dashboardResponse>) => {
        body.square.sent_payment_count = Number.MAX_SAFE_INTEGER + 1;
      },
    ],
    [
      "bad timezone",
      (body: ReturnType<typeof dashboardResponse>) => {
        body.date_range.timezone = "invalid/timezone";
      },
    ],
    [
      "non-UTC timestamp",
      (body: ReturnType<typeof dashboardResponse>) => {
        body.meta.last_refreshed_at = "2026-10-02T18:30:00-06:00";
      },
    ],
  ])("rejects %s", async (_name, mutate) => {
    const body = dashboardResponse();
    mutate(body);
    const result = await Effect.runPromise(
      Effect.either(
        makeDashboardApi(async () => jsonResponse(body)).get(range, "token"),
      ),
    );
    expect(Either.isLeft(result) && result.left._tag).toBe(
      "UnexpectedResponse",
    );
  });
  it.each([
    [400, "invalid_date_range", "InvalidDateRange"],
    [503, "service_unavailable", "ServiceUnavailable"],
    [401, "unauthenticated", "Unauthenticated"],
    [403, "forbidden", "Forbidden"],
    [500, "unknown", "UnexpectedResponse"],
  ])("decodes %s %s", async (status, code, tag) => {
    const result = await Effect.runPromise(
      Effect.either(
        makeDashboardApi(async () =>
          errorResponse(Number(status), String(code)),
        ).get(range, "token"),
      ),
    );
    expect(Either.isLeft(result) && result.left._tag).toBe(tag);
  });
  it("rejects unavailable numeric values and missing required nullable fields", async () => {
    for (const meta of [
      { ...dashboardResponse().meta, status: "unavailable" },
      {
        status: "unavailable",
        attribution_setting: "setting",
        reporting_date_basis: "impression",
      },
    ]) {
      const result = await Effect.runPromise(
        Effect.either(
          makeDashboardApi(async () =>
            jsonResponse({ ...dashboardResponse(), meta }),
          ).get(range, "token"),
        ),
      );
      expect(Either.isLeft(result) && result.left._tag).toBe(
        "UnexpectedResponse",
      );
    }
  });
  it("rejects malformed JSON and transport errors safely", async () => {
    for (const [fetcher, tag] of [
      [async () => new Response("{"), "UnexpectedResponse"],
      [
        async () => {
          throw new Error("offline");
        },
        "ServiceUnavailable",
      ],
    ] as const) {
      const result = await Effect.runPromise(
        Effect.either(makeDashboardApi(fetcher).get(range, "token")),
      );
      expect(Either.isLeft(result) && result.left._tag).toBe(tag);
    }
  });
});
