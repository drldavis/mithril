import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import type { Fetch } from "../api/http";
import {
  connectedResponse,
  errorResponse,
  jsonResponse,
  mockFetcher,
  sourcesResponse,
  testSession,
} from "../test/http";
afterEach(() => {
  window.history.replaceState(null, "", "/app");
  vi.useRealTimers();
});
describe("Data page", () => {
  it("permits uploads without Square and does not request Meta authorization", async () => {
    window.history.replaceState(null, "", "/data");
    const fallback = mockFetcher("setup");
    const fetcher = vi.fn<Fetch>((input, init) =>
      input === "/api/v1/reporting/sources"
        ? Promise.resolve(jsonResponse(sourcesResponse()))
        : fallback(input, init),
    );
    render(<App fetcher={fetcher} session={testSession()} signIn={null} />);
    expect(
      await screen.findByRole("button", { name: "Connect Square" }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("button", { name: "Review leads" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Meta/ }),
    ).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/currency/i)).not.toBeInTheDocument();
  });
  it("preserves Square callback feedback and date navigation", async () => {
    window.history.replaceState(
      null,
      "",
      "/connections?provider=square&result=connected&start_date=2026-09-01&end_date=2026-09-30",
    );
    render(
      <App fetcher={mockFetcher()} session={testSession()} signIn={null} />,
    );
    expect(
      await screen.findByText(
        "Square connected. Payment matching runs automatically.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Overview" })).toHaveAttribute(
      "href",
      "/app?start_date=2026-09-01&end_date=2026-09-30",
    );
    expect(
      screen.queryByLabelText("Ad account timezone"),
    ).not.toBeInTheDocument();
  });
  it("reuses Square authorization and prevents a second click while pending", async () => {
    window.history.replaceState(null, "", "/data");
    const navigation = vi.fn();
    render(
      <App
        fetcher={mockFetcher("setup")}
        session={testSession()}
        signIn={null}
        authorizeNavigation={navigation}
      />,
    );
    fireEvent.click(
      await screen.findByRole("button", { name: "Connect Square" }),
    );
    await waitFor(() => expect(navigation).toHaveBeenCalledTimes(1));
    expect(
      screen.getByRole("button", { name: "Connect Square" }),
    ).toBeDisabled();
  });
  it("allows upload status even if connection status fails", async () => {
    window.history.replaceState(null, "", "/data");
    const fallback = mockFetcher();
    const fetcher: Fetch = (input, init) =>
      input === "/api/v1/connections"
        ? Promise.resolve(errorResponse(503, "service_unavailable"))
        : fallback(input, init);
    render(<App fetcher={fetcher} session={testSession()} signIn={null} />);
    expect(
      await screen.findByRole("button", { name: "Review leads" }),
    ).toBeInTheDocument();
    expect(screen.getByText(/couldn't reach/)).toBeInTheDocument();
  });
  it.each(["not_started", "current", "stale"])(
    "keeps checking through the %s worker-start gap",
    async (initialStatus) => {
      vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
      window.history.replaceState(null, "", "/data");
      const fallback = mockFetcher();
      let reads = 0;
      const source = sourcesResponse();
      const fetcher: Fetch = (input, init) => {
        if (input !== "/api/v1/reporting/sources") return fallback(input, init);
        reads++;
        return Promise.resolve(
          jsonResponse({
            ...source,
            timezone: "America/Denver",
            leads: {
              ...source.leads,
              last_successful_import_at: "2026-10-10T20:00:00Z",
            },
            square: {
              status:
                reads === 1
                  ? initialStatus
                  : reads === 2
                    ? "processing"
                    : "current",
              reason:
                reads === 1 && initialStatus === "stale"
                  ? "refresh_overdue"
                  : null,
              payments_checked_through:
                reads >= 3
                  ? "2026-10-10T20:01:00Z"
                  : initialStatus === "not_started"
                    ? null
                    : "2026-10-08T20:00:00Z",
            },
          }),
        );
      };
      render(<App fetcher={fetcher} session={testSession()} signIn={null} />);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(1);
      });
      expect(
        screen.getByText(
          "New leads are saved. Waiting for Square matching to complete…",
        ),
      ).toBeInTheDocument();
      expect(
        screen.queryByText("Payment results are current."),
      ).not.toBeInTheDocument();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(5000);
      });
      expect(reads).toBe(2);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(5000);
      });
      expect(reads).toBe(3);
      expect(
        screen.getByText("Payment results are current."),
      ).toBeInTheDocument();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(15000);
      });
      expect(reads).toBe(3);
    },
  );
  it("bounds waiting checks and lets the user resume them", async () => {
    vi.useFakeTimers({ toFake: ["Date", "setTimeout", "clearTimeout"] });
    window.history.replaceState(null, "", "/data");
    const source = sourcesResponse();
    const fallback = mockFetcher();
    let reads = 0;
    const fetcher: Fetch = (input, init) => {
      if (input !== "/api/v1/reporting/sources") return fallback(input, init);
      reads++;
      return Promise.resolve(
        jsonResponse({
          ...source,
          leads: {
            ...source.leads,
            last_successful_import_at: "2026-10-10T20:00:00Z",
          },
          square: {
            status: "not_started",
            reason: null,
            payments_checked_through: null,
          },
        }),
      );
    };
    render(<App fetcher={fetcher} session={testSession()} signIn={null} />);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1);
    });
    expect(reads).toBe(1);
    vi.setSystemTime(Date.now() + 21 * 60 * 1000);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(reads).toBe(1);
    fireEvent.click(screen.getByRole("button", { name: "Refresh status" }));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1);
    });
    expect(reads).toBe(2);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(reads).toBe(3);
  });
  it("shows reconnect when Square needs authorization", async () => {
    window.history.replaceState(null, "", "/data");
    const fallback = mockFetcher();
    const body = connectedResponse();
    body.square.status = "needs_reauthorization";
    render(
      <App
        fetcher={(input, init) =>
          input === "/api/v1/connections"
            ? Promise.resolve(jsonResponse(body))
            : fallback(input, init)
        }
        session={testSession()}
        signIn={null}
      />,
    );
    expect(
      await screen.findByText("Reconnect Square to resume matching."),
    ).toBeInTheDocument();
  });
});
