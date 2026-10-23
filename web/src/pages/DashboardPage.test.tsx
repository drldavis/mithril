import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import type { Fetch } from "../api/http";
import {
  connectedResponse,
  dashboardResponse,
  deferredResponse,
  errorResponse,
  jsonResponse,
  mockFetcher,
  testSession,
} from "../test/http";
const query = "start_date=2026-09-01&end_date=2026-09-30";
beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-10-15T18:00:00Z"));
});
afterEach(() => {
  window.history.replaceState(null, "", "/app");
  vi.useRealTimers();
});
function show(fetcher: Fetch = mockFetcher(), search = query) {
  window.history.replaceState(null, "", `/app${search ? `?${search}` : ""}`);
  const session = testSession();
  render(
    <App fetcher={fetcher} session={session} signIn={<p>Clerk sign in</p>} />,
  );
  return session;
}
function summaryFetcher(body: unknown) {
  const fallback = mockFetcher();
  return vi.fn<Fetch>((input, init) =>
    String(input).startsWith("/api/v1/dashboard")
      ? Promise.resolve(jsonResponse(body))
      : fallback(input, init),
  );
}
async function customRange(start: string, end: string) {
  await screen.findByLabelText("Start date");
  fireEvent.change(screen.getByLabelText("Start date"), {
    target: { value: start },
  });
  fireEvent.change(screen.getByLabelText("End date"), {
    target: { value: end },
  });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
}
describe("Attribution Overview", () => {
  it("shows date fields immediately and retains drafts until Apply or Cancel", async () => {
    show();
    const start = await screen.findByLabelText("Start date");
    const end = screen.getByLabelText("End date");
    expect(start).toHaveValue("2026-09-01");
    expect(end).toHaveValue("2026-09-30");
    expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
    fireEvent.change(start, { target: { value: "2026-08-01" } });
    const review = await screen.findByRole("link", {
      name: /Review 10 unmatched/,
    });
    fireEvent.blur(start, { relatedTarget: review });
    expect(start).toHaveValue("2026-08-01");
    expect(review).toHaveAttribute(
      "href",
      `/payment-issues?${query}&category=unmatched`,
    );
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(start).toHaveValue("2026-09-01");
    expect(end).toHaveValue("2026-09-30");
  });
  it("renders the approved contract's metrics, source context, and read-only review link", async () => {
    show(summaryFetcher(dashboardResponse()));
    const meta = await screen.findByRole("region", {
      name: "Meta Ad Performance",
    });
    const square = screen.getByRole("region", {
      name: "Square Payment Coverage",
    });
    expect(within(meta).getByText(/Meta attributed/)).toHaveTextContent(
      "Meta attributed $3.25 in revenue per $1 spent",
    );
    expect(within(meta).getByText("$2,400.00")).toBeVisible();
    expect(within(meta).getByText("$7,800.00")).toBeVisible();
    expect(within(square).getByText("85.95%")).toBeVisible();
    expect(within(square).getByText("14.05% not sent")).toBeVisible();
    expect(within(square).getByText("$7,950.00")).toBeVisible();
    expect(within(square).getByText("$1,300.00")).toBeVisible();
    expect(
      within(square).getByText(/Completed payment value:/),
    ).toHaveTextContent("$9,250.00 USD · Sent payments: 64");
    expect(
      screen.getByRole("link", { name: /Review 10 unmatched/ }),
    ).toHaveAttribute("href", `/payment-issues?${query}&category=unmatched`);
    expect(screen.queryByText(/Sending successfully/)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Review delivery attention" }),
    ).not.toBeInTheDocument();
  });
  it.each([
    "stale",
    "square-stale",
    "partial-unavailable",
    "square-unavailable",
    "unavailable",
  ] as const)("keeps independent source states for %s", async (scenario) => {
    show(mockFetcher(scenario));
    const meta = await screen.findByRole("region", {
      name: "Meta Ad Performance",
    });
    const square = screen.getByRole("region", {
      name: "Square Payment Coverage",
    });
    if (scenario === "stale") {
      expect(within(meta).getByText("Stale reporting")).toBeVisible();
      expect(within(square).getByText("Current sync")).toBeVisible();
      expect(within(meta).getByText("$2,400.00")).toBeVisible();
    }
    if (scenario === "square-stale") {
      expect(within(square).getByText("Stale sync")).toBeVisible();
      expect(within(meta).getByText("Current reporting")).toBeVisible();
    }
    if (scenario === "partial-unavailable" || scenario === "unavailable") {
      expect(
        within(meta).getByText("Meta reporting is unavailable"),
      ).toBeVisible();
      expect(within(meta).queryByText("$0.00")).not.toBeInTheDocument();
    }
    if (scenario === "square-unavailable" || scenario === "unavailable") {
      expect(
        within(square).getByText(/Payment coverage is unavailable/),
      ).toBeVisible();
      expect(
        within(square).queryByRole("link", { name: /Review .* unmatched/ }),
      ).not.toBeInTheDocument();
    }
    if (scenario === "partial-unavailable")
      expect(within(square).getByText("$7,950.00")).toBeVisible();
    if (scenario === "square-unavailable")
      expect(within(meta).getByText("$7,800.00")).toBeVisible();
  });
  it("shows zero spend with revenue without claiming a return", async () => {
    show(mockFetcher("zero-spend"));
    expect(
      await screen.findByText("No ad spend in this date range"),
    ).toBeVisible();
    expect(screen.getByText("$7,800.00")).toBeVisible();
    expect(screen.queryByText(/Meta attributed/)).not.toBeInTheDocument();
  });
  it("shows zero revenue with positive spend as a legitimate zero ROAS", async () => {
    const body = dashboardResponse();
    body.meta.attributed_revenue.amount_minor = 0;
    body.meta.roas = 0;
    show(summaryFetcher(body));
    expect(await screen.findByText(/Meta attributed/)).toHaveTextContent(
      "Meta attributed $0 in revenue per $1 spent",
    );
  });
  it("explains no completed payments while preserving numeric zeros", async () => {
    show(mockFetcher("empty"));
    expect(await screen.findByText(/No completed payments/)).toBeVisible();
    expect(
      screen.getByRole("link", { name: /Review 0 unmatched/ }),
    ).toBeVisible();
    expect(screen.getAllByText("$0.00").length).toBeGreaterThan(0);
    expect(screen.queryByText("0% sent")).not.toBeInTheDocument();
  });
  it("uses currency minor-unit precision and keeps source currencies distinct", async () => {
    const body = dashboardResponse();
    body.meta.spend = { amount_minor: 2400, currency: "JPY" };
    body.meta.attributed_revenue = { amount_minor: 7800, currency: "JPY" };
    body.square.sent_payment_value = { amount_minor: 7950, currency: "KWD" };
    show(summaryFetcher(body));
    expect(await screen.findByText("¥2,400")).toBeVisible();
    expect(screen.getByText("¥7,800")).toBeVisible();
    expect(screen.getByText(/7\.950/)).toBeVisible();
    expect(screen.getByText("JPY ad spend")).toBeVisible();
    expect(screen.getByText("KWD sent to Meta")).toBeVisible();
  });
  it("does not compare incompatible Meta currencies on a shared chart", async () => {
    const body = dashboardResponse();
    body.meta.attributed_revenue.currency = "EUR";
    show(summaryFetcher(body));
    expect(
      await screen.findByText(/Spend and revenue use different currencies/),
    ).toBeVisible();
    expect(screen.queryByText(/Meta attributed/)).not.toBeInTheDocument();
  });
  it("shows exactly one delivery-attention warning with the selected dates", async () => {
    show(mockFetcher("delivery-attention"));
    const link = await screen.findByRole("link", {
      name: "Review delivery attention",
    });
    expect(
      screen.getAllByText("3 payments need delivery attention."),
    ).toHaveLength(1);
    expect(link).toHaveAttribute(
      "href",
      `/payment-issues?${query}&category=delivery_attention`,
    );
  });
  it.each([
    ["2026-10-01T02:00:00Z", "2026-08-31", "2026-09-29"],
    ["2026-03-09T05:30:00Z", "2026-02-06", "2026-03-07"],
    ["2027-01-01T04:00:00Z", "2026-12-01", "2026-12-30"],
  ])("defaults using account calendar days at %s", async (now, start, end) => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date(now));
    const fallback = mockFetcher();
    const pending = deferredResponse();
    const fetcher = vi.fn<Fetch>((input, init) =>
      String(input) === "/api/v1/connections"
        ? pending.promise
        : fallback(input, init),
    );
    show(fetcher, "");
    await screen.findByText("Choosing reporting dates…");
    expect(
      fetcher.mock.calls.some(([path]) =>
        String(path).startsWith("/api/v1/dashboard"),
      ),
    ).toBe(false);
    await act(async () => pending.resolve(jsonResponse(connectedResponse())));
    await screen.findByRole("region", { name: "Meta Ad Performance" });
    expect(
      fetcher.mock.calls.some(
        ([path]) =>
          String(path) ===
          `/api/v1/dashboard?start_date=${start}&end_date=${end}`,
      ),
    ).toBe(true);
  });
  it.each(["failed", "missing"])(
    "allows reporting when account timezone is %s",
    async (mode) => {
      const fallback = mockFetcher();
      const body = connectedResponse();
      const fetcher = vi.fn<Fetch>((input, init) =>
        String(input) === "/api/v1/connections"
          ? Promise.resolve(
              mode === "failed"
                ? errorResponse(503, "service_unavailable")
                : jsonResponse({
                    ...body,
                    meta: { ...body.meta, ad_account: null },
                  }),
            )
          : fallback(input, init),
      );
      show(fetcher, "");
      expect(
        await screen.findByRole("region", { name: "Meta Ad Performance" }),
      ).toBeVisible();
      expect(
        new URLSearchParams(window.location.search).get("start_date"),
      ).toMatch(/^\d{4}-\d{2}-\d{2}$/);
    },
  );
  it("cancels edits and applies a custom range only after validation", async () => {
    const fetcher = vi.fn<Fetch>(mockFetcher());
    show(fetcher);
    await screen.findByRole("region", { name: "Meta Ad Performance" });
    const dashboardCalls = () =>
      fetcher.mock.calls.filter(([path]) =>
        String(path).startsWith("/api/v1/dashboard"),
      );
    fireEvent.change(screen.getByLabelText("Start date"), {
      target: { value: "2026-09-10" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(dashboardCalls()).toHaveLength(1);
    await customRange("2026-09-20", "2026-09-10");
    expect(screen.getByRole("alert")).toHaveTextContent("Enter valid dates");
    expect(dashboardCalls()).toHaveLength(1);
    fireEvent.change(screen.getByLabelText("End date"), {
      target: { value: "2026-09-25" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    await screen.findByRole("region", { name: "Meta Ad Performance" });
    expect(dashboardCalls()).toHaveLength(2);
    expect(
      screen.getByRole("link", { name: /Review 10 unmatched/ }),
    ).toHaveAttribute(
      "href",
      "/payment-issues?start_date=2026-09-20&end_date=2026-09-25&category=unmatched",
    );
  });
  it.each([
    "start_date=2026-02-30&end_date=2026-03-01",
    "start_date=2026-09-01",
    "start_date=2026-09-30&end_date=2026-09-01",
  ])("does not send invalid URL dates %s", async (search) => {
    const fetcher = vi.fn<Fetch>(mockFetcher());
    show(fetcher, search);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "URL contains invalid dates",
    );
    expect(
      fetcher.mock.calls.some(([path]) =>
        String(path).startsWith("/api/v1/dashboard"),
      ),
    ).toBe(false);
  });
  it("shows an actionable backend date error", async () => {
    const fallback = mockFetcher();
    show((input, init) =>
      String(input).startsWith("/api/v1/dashboard")
        ? Promise.resolve(errorResponse(400, "invalid_date_range"))
        : fallback(input, init),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Choose a valid start and end date",
    );
    expect(screen.getByLabelText("Start date")).toBeEnabled();
  });
  it.each([false, true])(
    "ignores an obsolete dashboard response (401=%s)",
    async (unauthorized) => {
      const pending = deferredResponse();
      const fallback = mockFetcher();
      const fetcher = vi.fn<Fetch>((input, init) =>
        String(input) === `/api/v1/dashboard?${query}`
          ? pending.promise
          : fallback(input, init),
      );
      const session = show(fetcher);
      await screen.findByText("Loading dashboard…");
      await customRange("2026-09-10", "2026-09-20");
      await screen.findByRole("region", { name: "Meta Ad Performance" });
      await act(async () =>
        pending.resolve(
          unauthorized
            ? errorResponse(401, "unauthenticated")
            : jsonResponse(dashboardResponse()),
        ),
      );
      expect(session.signOut).not.toHaveBeenCalled();
      expect(screen.queryByText("$2,400.00")).not.toBeInTheDocument();
      expect(screen.getByText(/Inclusive dates:/)).toHaveTextContent(
        "2026-09-10 – 2026-09-20",
      );
    },
  );
  it("hides previous metrics during a changed range and retries HTTP failures", async () => {
    const pending = deferredResponse();
    const fallback = mockFetcher();
    let fail = true;
    const fetcher: Fetch = (input, init) =>
      String(input).startsWith("/api/v1/dashboard") &&
      !String(input).includes(query)
        ? fail
          ? pending.promise
          : fallback(input, init)
        : fallback(input, init);
    show(fetcher);
    await screen.findByText("$2,400.00");
    await customRange("2026-09-10", "2026-09-20");
    expect(screen.getByText("Loading dashboard…")).toBeVisible();
    expect(screen.queryByText("$2,400.00")).not.toBeInTheDocument();
    await act(async () =>
      pending.resolve(errorResponse(503, "service_unavailable")),
    );
    fail = false;
    fireEvent.click(
      await screen.findByRole("button", { name: "Retry dashboard" }),
    );
    expect(
      await screen.findByRole("region", { name: "Meta Ad Performance" }),
    ).toBeVisible();
  });
});
