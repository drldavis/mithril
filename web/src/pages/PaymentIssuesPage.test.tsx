import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import type { Fetch } from "../api/http";
import {
  dashboardResponse,
  deferredResponse,
  errorResponse,
  jsonResponse,
  mockFetcher,
  testSession,
} from "../test/http";
const range = "start_date=2026-09-01&end_date=2026-09-30";
const issue = (id: string) => ({
  id,
  completed_at: "2026-09-14T02:05:00Z",
  amount: { amount_minor: 13000, currency: "USD" },
  category: "unmatched",
  reason: "no_usable_customer_identifier",
});
beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-10-15T18:00:00Z"));
});
afterEach(() => {
  window.history.replaceState(null, "", "/");
  vi.useRealTimers();
});
function show(
  fetcher: Fetch = mockFetcher(),
  path = `/payment-issues?${range}&category=unmatched`,
) {
  window.history.replaceState(null, "", path);
  const session = testSession();
  render(
    <App fetcher={fetcher} session={session} signIn={<p>Clerk sign in</p>} />,
  );
  return session;
}
describe("Read-only payment review", () => {
  it("follows unmatched review with dates/timezone and restores link focus on return", async () => {
    const fetcher = vi.fn<Fetch>(mockFetcher());
    show(fetcher, `/?${range}`);
    fireEvent.click(
      await screen.findByRole("link", { name: /Review 10 unmatched/ }),
    );
    expect(
      await screen.findByRole("heading", { name: "Unmatched payments" }),
    ).toHaveFocus();
    expect(
      await screen.findByRole("table", { name: "Unmatched payments" }),
    ).toBeVisible();
    expect(
      screen.getAllByText(/No usable email or phone/).length,
    ).toBeGreaterThan(0);
    expect(screen.getAllByText(/No linked customer/).length).toBeGreaterThan(0);
    expect(
      screen.getByText("Payment completion time · America/Denver"),
    ).toBeVisible();
    expect(
      fetcher.mock.calls.filter(([path]) =>
        String(path).startsWith("/api/v1/dashboard"),
      ),
    ).toHaveLength(1);
    fireEvent.click(screen.getByRole("link", { name: /Back to dashboard/ }));
    expect(
      await screen.findByRole("link", { name: /Review 10 unmatched/ }),
    ).toHaveFocus();
    expect(window.location.search).toBe(`?${range}`);
  });
  it("follows delivery attention and shows only safe reasons and amounts", async () => {
    show(mockFetcher("delivery-attention"), `/?${range}`);
    fireEvent.click(
      await screen.findByRole("link", { name: "Review delivery attention" }),
    );
    expect(
      await screen.findByRole("table", {
        name: "Payments needing delivery attention",
      }),
    ).toBeVisible();
    expect(screen.getByText("Delivery failed")).toBeVisible();
    expect(screen.getAllByText("Delivery outcome unknown")).toHaveLength(2);
    expect(
      screen.queryByRole("button", { name: /Retry delivery/ }),
    ).not.toBeInTheDocument();
    expect(window.location.search).toContain("category=delivery_attention");
  });
  it("loads direct-entry reporting context before presenting timestamp labels", async () => {
    const pending = deferredResponse();
    const fallback = mockFetcher();
    show((input, init) =>
      String(input).startsWith("/api/v1/dashboard")
        ? pending.promise
        : String(input).startsWith("/api/v1/payment-issues")
          ? Promise.resolve(
              jsonResponse({ issues: [issue("one")], next_cursor: null }),
            )
          : fallback(input, init),
    );
    expect(
      await screen.findByText("Loading reporting timezone…"),
    ).toBeVisible();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    await act(async () => pending.resolve(jsonResponse(dashboardResponse())));
    expect(await screen.findByRole("table")).toHaveTextContent(
      "Sep 13, 2026, 8:05 PM (America/Denver)",
    );
  });
  it("labels UTC honestly when reporting context fails", async () => {
    const fallback = mockFetcher();
    show((input, init) =>
      String(input).startsWith("/api/v1/dashboard")
        ? Promise.resolve(errorResponse(503, "service_unavailable"))
        : String(input).startsWith("/api/v1/payment-issues")
          ? Promise.resolve(
              jsonResponse({ issues: [issue("one")], next_cursor: null }),
            )
          : fallback(input, init),
    );
    expect(await screen.findByRole("table")).toHaveTextContent(
      "Sep 14, 2026, 2:05 AM (UTC)",
    );
    expect(
      screen.getByText(/UTC \(reporting timezone unavailable\)/),
    ).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Retry reporting context" }),
    ).toBeEnabled();
  });
  it.each(["unmatched", "delivery_attention"])(
    "shows the empty %s state",
    async (category) => {
      show(
        mockFetcher("empty"),
        `/payment-issues?${range}&category=${category}`,
      );
      expect(
        await screen.findByText(
          category === "unmatched"
            ? "No unmatched payments in this date range."
            : "No payments need delivery attention in this date range.",
        ),
      ).toBeVisible();
      expect(
        screen.queryByRole("button", { name: "Load more" }),
      ).not.toBeInTheDocument();
    },
  );
  it("retains rows, retries the same opaque cursor, deduplicates, and preserves Load more focus", async () => {
    const fallback = mockFetcher();
    const pending = deferredResponse();
    let nextAttempt = 0;
    const fetcher = vi.fn<Fetch>((input, init) => {
      if (!String(input).startsWith("/api/v1/payment-issues"))
        return fallback(input, init);
      const url = new URL(String(input), "https://test.example");
      if (!url.searchParams.has("cursor"))
        return Promise.resolve(
          jsonResponse({ issues: [issue("one")], next_cursor: "opaque/+&=" }),
        );
      nextAttempt++;
      return nextAttempt === 1
        ? pending.promise
        : Promise.resolve(
            jsonResponse({
              issues: [issue("one"), issue("two")],
              next_cursor: null,
            }),
          );
    });
    show(fetcher);
    const more = await screen.findByRole("button", { name: "Load more" });
    more.focus();
    fireEvent.click(more);
    expect(more).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(more);
    await waitFor(() => expect(nextAttempt).toBe(1));
    expect(screen.getByRole("table")).toBeVisible();
    await act(async () =>
      pending.resolve(errorResponse(503, "service_unavailable")),
    );
    fireEvent.click(
      await screen.findByRole("button", { name: "Retry loading more" }),
    );
    expect(await screen.findByText("2 payments shown")).toBeVisible();
    expect(screen.getAllByRole("row")).toHaveLength(3);
    expect(
      screen.getByRole("button", { name: "All payments loaded" }),
    ).toHaveAttribute("aria-disabled", "true");
    expect(more).toHaveFocus();
    const urls = fetcher.mock.calls
      .filter(([path]) => String(path).startsWith("/api/v1/payment-issues"))
      .map(([path]) => new URL(String(path), "https://test.example"));
    expect(urls[0].searchParams.has("cursor")).toBe(false);
    expect(urls.slice(1).map((url) => url.searchParams.get("cursor"))).toEqual([
      "opaque/+&=",
      "opaque/+&=",
    ]);
  });
  it("clears pages and cursors on range change and ignores the old next page", async () => {
    const pending = deferredResponse();
    const fallback = mockFetcher();
    const fetcher = vi.fn<Fetch>((input, init) =>
      String(input).startsWith("/api/v1/payment-issues") &&
      String(input).includes("cursor=")
        ? pending.promise
        : fallback(input, init),
    );
    show(fetcher);
    fireEvent.click(await screen.findByRole("button", { name: "Load more" }));
    fireEvent.click(screen.getByRole("button", { name: "Edit dates" }));
    fireEvent.change(screen.getByLabelText("Start date"), {
      target: { value: "2026-09-20" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    expect(await screen.findByText("5 payments shown")).toBeVisible();
    await act(async () =>
      pending.resolve(
        jsonResponse({ issues: [issue("obsolete")], next_cursor: null }),
      ),
    );
    expect(screen.getByText("5 payments shown")).toBeVisible();
    const last = fetcher.mock.calls
      .filter(([path]) => String(path).startsWith("/api/v1/payment-issues"))
      .at(-1)!;
    expect(String(last[0])).toBe(
      "/api/v1/payment-issues?start_date=2026-09-20&end_date=2026-09-30&category=unmatched&limit=50",
    );
    expect(screen.queryByText(/Sep 14, 2026/)).not.toBeInTheDocument();
  });
  it("clears old category data and ignores an obsolete 401 during navigation", async () => {
    const pending = deferredResponse();
    const fallback = mockFetcher("delivery-attention");
    const fetcher: Fetch = (input, init) =>
      String(input).startsWith("/api/v1/payment-issues") &&
      String(input).includes("category=unmatched")
        ? pending.promise
        : fallback(input, init);
    const session = show(fetcher);
    await screen.findByText("Loading payments…");
    fireEvent.click(screen.getByRole("link", { name: /Back to dashboard/ }));
    fireEvent.click(
      await screen.findByRole("link", { name: "Review delivery attention" }),
    );
    expect(await screen.findByText("Delivery failed")).toBeVisible();
    await act(async () =>
      pending.resolve(errorResponse(401, "unauthenticated")),
    );
    expect(session.signOut).not.toHaveBeenCalled();
    expect(screen.getByText("Delivery failed")).toBeVisible();
  });
  it("handles browser back and forward with range and page-heading focus", async () => {
    show(mockFetcher(), `/?${range}`);
    fireEvent.click(
      await screen.findByRole("link", { name: /Review 10 unmatched/ }),
    );
    await screen.findByRole("table");
    await act(async () => {
      window.history.back();
    });
    await waitFor(() =>
      expect(
        screen.getByRole("link", { name: /Review 10 unmatched/ }),
      ).toHaveFocus(),
    );
    await act(async () => {
      window.history.forward();
    });
    await waitFor(() =>
      expect(
        screen.getByRole("heading", { name: "Unmatched payments" }),
      ).toHaveFocus(),
    );
    expect(window.location.search).toBe(`?${range}&category=unmatched`);
  });
  it("does not request an invalid issue category", async () => {
    const fetcher = vi.fn<Fetch>(mockFetcher());
    show(fetcher, `/payment-issues?${range}&category=all`);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Choose an unmatched or delivery-attention review",
    );
    expect(
      fetcher.mock.calls.some(([path]) =>
        String(path).startsWith("/api/v1/payment-issues"),
      ),
    ).toBe(false);
  });
});
