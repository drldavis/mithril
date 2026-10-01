import { Effect, Either } from "effect";
import { describe, expect, it, vi } from "vitest";
import { makePaymentIssuesApi } from "./PaymentIssuesApi";
import { errorResponse, jsonResponse } from "../test/http";
import type { Fetch } from "./http";
const range = { start_date: "2026-09-01", end_date: "2026-09-30" };
const payment = {
  id: "payment-1",
  completed_at: "2026-09-14T21:05:00Z",
  amount: { amount_minor: 13000, currency: "USD" },
  category: "unmatched",
  reason: "no_usable_customer_identifier",
};
describe("Payment issues HTTP contract", () => {
  it("omits first-page cursor and safely encodes an opaque next cursor", async () => {
    const fetcher = vi.fn<Fetch>(async () =>
      jsonResponse({ issues: [payment], next_cursor: "next/+&=?" }),
    );
    const api = makePaymentIssuesApi(fetcher);
    const first = await Effect.runPromise(
      api.get(range, "unmatched", null, "token"),
    );
    await Effect.runPromise(
      api.get(range, "unmatched", first.next_cursor, "next-token"),
    );
    const firstUrl = new URL(
      String(fetcher.mock.calls[0][0]),
      "https://example.test",
    );
    const nextUrl = new URL(
      String(fetcher.mock.calls[1][0]),
      "https://example.test",
    );
    expect(firstUrl.pathname).toBe("/api/v1/payment-issues");
    expect(Object.fromEntries(firstUrl.searchParams)).toEqual({
      ...range,
      category: "unmatched",
      limit: "50",
    });
    expect(nextUrl.searchParams.get("cursor")).toBe("next/+&=?");
    expect(fetcher.mock.calls[1][1]?.headers).toEqual({
      Authorization: "Bearer next-token",
    });
  });
  it.each([
    "customer_not_linked",
    "no_usable_customer_identifier",
    "delivery_failed",
    "delivery_outcome_unknown",
  ])("decodes safe reason %s", async (reason) => {
    const category = reason.startsWith("delivery")
      ? "delivery_attention"
      : "unmatched";
    const result = await Effect.runPromise(
      makePaymentIssuesApi(async () =>
        jsonResponse({
          issues: [{ ...payment, category, reason }],
          next_cursor: null,
        }),
      ).get(range, category, null, "token"),
    );
    expect(result.issues[0].reason).toBe(reason);
  });
  it.each([
    { ...payment, reason: "delivery_failed" },
    { ...payment, category: "all" },
    { ...payment, reason: "raw_provider_error" },
    { ...payment, amount: null },
    { ...payment, completed_at: "2026-02-30T00:00:00Z" },
  ])("rejects malformed or mismatched payment %j", async (issue) => {
    const result = await Effect.runPromise(
      Effect.either(
        makePaymentIssuesApi(async () =>
          jsonResponse({ issues: [issue], next_cursor: null }),
        ).get(range, "unmatched", null, "token"),
      ),
    );
    expect(Either.isLeft(result) && result.left._tag).toBe(
      "UnexpectedResponse",
    );
  });
  it("decodes invalid_request and rejects a missing cursor field", async () => {
    for (const [response, tag] of [
      [errorResponse(400, "invalid_request"), "InvalidRequest"],
      [jsonResponse({ issues: [] }), "UnexpectedResponse"],
    ] as const) {
      const result = await Effect.runPromise(
        Effect.either(
          makePaymentIssuesApi(async () => response).get(
            range,
            "unmatched",
            null,
            "token",
          ),
        ),
      );
      expect(Either.isLeft(result) && result.left._tag).toBe(tag);
    }
  });
});
