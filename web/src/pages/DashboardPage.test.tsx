import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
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
beforeEach(() => window.history.replaceState(null, "", "/app"));
afterEach(() => {
  window.history.replaceState(null, "", "/app");
  vi.useRealTimers();
});
function show(body: unknown = dashboardResponse(), override?: Fetch) {
  const fallback = mockFetcher();
  const fetcher = vi.fn<Fetch>((input, init) =>
    String(input).startsWith("/api/v1/dashboard")
      ? override
        ? override(input, init)
        : Promise.resolve(jsonResponse(body))
      : fallback(input, init),
  );
  const session = testSession();
  render(
    <App fetcher={fetcher} session={session} signIn={<p>Sign in now</p>} />,
  );
  return { fetcher, session };
}
describe("Uploaded lead results", () => {
  it("shows exactly the two answers and preserves server default dates", async () => {
    const { fetcher } = show();
    expect(await screen.findByText("$300.00")).toBeInTheDocument();
    expect(screen.getByText("25% converted so far")).toBeInTheDocument();
    expect(
      screen.getByText("2 unverified form submissions"),
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/ROAS|Sent to Meta|Delivery attention/),
    ).not.toBeInTheDocument();
    expect(
      fetcher.mock.calls.some(([url]) => url === "/api/v1/dashboard"),
    ).toBe(true);
    expect(window.location.search).toBe("");
  });
  it("distinguishes legitimate zero from unavailable spend", async () => {
    const body = dashboardResponse();
    show({
      ...body,
      leads: {
        ...body.leads,
        verified_count: 0,
        converted_count: 0,
        conversion_rate: null,
        unverified_submission_count: 0,
      },
      spend: { status: "unavailable", reason: "not_uploaded", money: null },
      revenue: { ...body.revenue, money: { amount_minor: 0, currency: "USD" } },
    });
    expect(await screen.findByText("$0.00")).toBeInTheDocument();
    expect(screen.getByText("— converted so far")).toBeInTheDocument();
    expect(screen.getByText("Not uploaded yet.")).toBeInTheDocument();
  });
  it("retains stale values and shows currency availability independently", async () => {
    const body = dashboardResponse();
    show({
      ...body,
      leads: {
        ...body.leads,
        status: "stale",
        reason: "square_refresh_failed",
      },
      revenue: { status: "unavailable", reason: "mixed_currency", money: null },
    });
    expect(await screen.findByText("25% converted so far")).toBeInTheDocument();
    expect(
      screen.getByText(/Stale · Payment refresh failed/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Matched payments contain different currencies/),
    ).toBeInTheDocument();
    expect(screen.getByText("$100.00")).toBeInTheDocument();
  });
  it("applies explicit dates and carries dates into Data navigation", async () => {
    const { fetcher } = show();
    await screen.findByText("$300.00");
    fireEvent.change(screen.getByLabelText("Start date"), {
      target: { value: "2026-08-01" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    await waitFor(() =>
      expect(
        fetcher.mock.calls.some(([url]) =>
          String(url).includes("start_date=2026-08-01"),
        ),
      ).toBe(true),
    );
    fireEvent.click(
      within(screen.getByRole("navigation")).getByRole("link", {
        name: "Data",
      }),
    );
    expect(
      await screen.findByRole("heading", { name: "Data", level: 1 }),
    ).toBeInTheDocument();
    expect(window.location.search).toContain("start_date=2026-08-01");
  });
  it("does not silently fix invalid explicit date ranges", async () => {
    window.history.replaceState(
      null,
      "",
      "/app?start_date=2026-02-30&end_date=2026-03-01",
    );
    const { fetcher } = show();
    await screen.findByText(/URL contains invalid dates/);
    expect(
      fetcher.mock.calls.some(([url]) =>
        String(url).startsWith("/api/v1/dashboard"),
      ),
    ).toBe(false);
  });
  it("shows gap unavailability without truncating an explicit range", async () => {
    const body = dashboardResponse();
    show({
      ...body,
      actual_date_range: null,
      leads: {
        status: "unavailable",
        reason: "outside_uploaded_periods",
        verified_count: null,
        converted_count: null,
        conversion_rate: null,
        unverified_submission_count: null,
        unverified_reasons: {},
      },
    });
    await screen.findByText(
      "The selected dates are not fully covered by your uploads.",
    );
    expect(
      screen.getByText("No covered reporting period is available yet."),
    ).toBeInTheDocument();
  });
  it("refreshes unavailable uploaded dates when matching publishes", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    window.history.replaceState(
      null,
      "",
      "/app?start_date=2026-09-01&end_date=2026-09-30",
    );
    const complete = dashboardResponse();
    let published = false;
    show(null, async () =>
      jsonResponse(
        published
          ? complete
          : {
              ...complete,
              leads: {
                status: "unavailable",
                reason: "processing",
                verified_count: null,
                converted_count: null,
                conversion_rate: null,
                unverified_submission_count: null,
                unverified_reasons: {},
              },
              revenue: {
                status: "unavailable",
                reason: "processing",
                money: null,
              },
            },
      ),
    );
    await screen.findAllByText(/Updating results/);
    expect(screen.queryByText("$300.00")).not.toBeInTheDocument();
    published = true;
    await act(async () => {
      vi.advanceTimersByTime(5000);
    });
    expect(await screen.findByText("$300.00")).toBeInTheDocument();
    expect(screen.getByText("25% converted so far")).toBeInTheDocument();
  });
  it("retries a failed report read", async () => {
    let count = 0;
    show(null, async () =>
      ++count === 1
        ? errorResponse(503, "service_unavailable")
        : jsonResponse(dashboardResponse()),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Retry" }));
    expect(await screen.findByText("$300.00")).toBeInTheDocument();
  });
  it("aborts requests when navigating away", async () => {
    const delayed = deferredResponse();
    let signal: AbortSignal | undefined;
    show(null, (_url, init) => {
      signal = init?.signal as AbortSignal;
      return delayed.promise;
    });
    await waitFor(() => expect(signal).toBeDefined());
    fireEvent.click(screen.getByRole("link", { name: "Data" }));
    await screen.findByRole("heading", { name: "Data", level: 1 });
    expect(signal?.aborted).toBe(true);
  });
  it("does not cancel a slow refresh to start the next polling request", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    const waiting = deferredResponse();
    let calls = 0;
    let activeSignal: AbortSignal | undefined;
    const body = dashboardResponse();
    show(null, (_input, init) => {
      calls++;
      if (calls === 1)
        return Promise.resolve(
          jsonResponse({
            ...body,
            leads: { ...body.leads, status: "stale", reason: "processing" },
          }),
        );
      activeSignal = init?.signal as AbortSignal;
      return waiting.promise;
    });
    await screen.findByText("$300.00");
    await act(async () => {
      vi.advanceTimersByTime(5000);
    });
    await waitFor(() => expect(calls).toBe(2));
    await act(async () => {
      vi.advanceTimersByTime(15000);
    });
    expect(calls).toBe(2);
    expect(activeSignal?.aborted).toBe(false);
    await act(async () => {
      waiting.resolve(jsonResponse(body));
    });
  });
  it("handles report authorization failure", async () => {
    show(null, async () => errorResponse(401, "unauthenticated"));
    expect(await screen.findByText("Sign in now")).toBeInTheDocument();
  });
});
