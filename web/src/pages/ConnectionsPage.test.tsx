import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import type { Fetch } from "../api/http";
import {
  connectedResponse,
  deferredResponse,
  errorResponse,
  jsonResponse,
  mockFetcher,
  testSession,
} from "../test/http";
import type { ClerkSession } from "../auth/ClerkSession";

afterEach(() => {
  window.history.replaceState(null, "", "/app");
});

function renderConnections(
  fetcher: Fetch = mockFetcher(),
  options: {
    session?: ClerkSession;
    search?: string;
    authorizeNavigation?: (url: string) => void;
  } = {},
) {
  window.history.replaceState(null, "", `/connections${options.search ?? ""}`);
  const session = options.session ?? testSession();
  const authorizeNavigation = options.authorizeNavigation ?? vi.fn();
  const view = render(
    <App
      session={session}
      fetcher={fetcher}
      signIn={<p>Clerk sign in</p>}
      authorizeNavigation={authorizeNavigation}
    />,
  );
  return { ...view, session, authorizeNavigation };
}

function connectionsFetcher(body: unknown): Fetch {
  const fallback = mockFetcher();
  return (input, init) =>
    String(input) === "/api/v1/connections"
      ? Promise.resolve(jsonResponse(body))
      : fallback(input, init);
}

function selectionFetcher(override?: Fetch): Fetch {
  const response = connectedResponse();
  const fallback = mockFetcher();
  let saved = false;
  return async (input, init) => {
    const path = String(input);
    if (path === "/api/v1/connections")
      return jsonResponse({
        ...response,
        meta: {
          ...response.meta,
          status: saved ? "connected" : "selection_required",
        },
      });
    if (path === "/api/v1/connections/meta/selection") {
      if (override) return override(input, init);
      saved = true;
      return jsonResponse({
        status: "connected",
        ad_account: response.meta.ad_account,
        dataset: response.meta.dataset,
      });
    }
    return fallback(input, init);
  };
}

async function chooseAssets() {
  fireEvent.change(await screen.findByLabelText("Ad account"), {
    target: { value: "act_123" },
  });
}

describe("Provider connections", () => {
  it("preserves selected assets through an ordinary parent rerender", async () => {
    const fetcher = selectionFetcher();
    const session = testSession();
    const view = renderConnections(fetcher, { session });
    await chooseAssets();
    view.rerender(
      <App fetcher={fetcher} session={session} signIn={<p>Clerk sign in</p>} />,
    );
    expect(screen.getByLabelText("Ad account")).toHaveValue("act_123");
    expect(screen.queryByLabelText("Dataset")).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Save selection" }),
    ).toBeEnabled();
  });

  it("preserves in-flight authorization through an ordinary parent rerender", async () => {
    const pending = deferredResponse();
    const fallback = mockFetcher("setup");
    const fetcher = vi.fn<Fetch>((input, init) =>
      String(input).endsWith("/authorize")
        ? pending.promise
        : fallback(input, init),
    );
    const session = testSession();
    const authorizeNavigation = vi.fn();
    const view = renderConnections(fetcher, { session, authorizeNavigation });
    fireEvent.click(
      await screen.findByRole("button", { name: "Connect Meta" }),
    );
    await waitFor(() =>
      expect(
        fetcher.mock.calls.some(([path]) =>
          String(path).endsWith("/authorize"),
        ),
      ).toBe(true),
    );
    view.rerender(
      <App
        fetcher={fetcher}
        session={session}
        signIn={<p>Clerk sign in</p>}
        authorizeNavigation={authorizeNavigation}
      />,
    );
    await act(async () =>
      pending.resolve(
        jsonResponse({
          authorization_url: "https://provider.example/authorize",
        }),
      ),
    );
    await waitFor(() =>
      expect(authorizeNavigation).toHaveBeenCalledWith(
        "https://provider.example/authorize",
      ),
    );
  });

  it("keeps selection pending and prevents duplicate saves", async () => {
    const pending = deferredResponse();
    const write = vi.fn<Fetch>(() => pending.promise);
    renderConnections(selectionFetcher(write));
    await chooseAssets();
    const button = screen.getByRole("button", { name: "Save selection" });
    fireEvent.click(button);
    expect(button).toBeDisabled();
    expect(screen.getByLabelText("Ad account")).toBeDisabled();
    fireEvent.click(button);
    await screen.findByText("Finishing Meta setup…");
    await waitFor(() => expect(write).toHaveBeenCalledOnce());
    const { meta } = connectedResponse();
    await act(async () =>
      pending.resolve(
        jsonResponse({
          status: "connected",
          ad_account: meta.ad_account,
          dataset: meta.dataset,
        }),
      ),
    );
    expect(
      await screen.findByText("Meta selection saved."),
    ).toBeInTheDocument();
  });

  it("offers reconnect when the asset read says the connection is no longer ready", async () => {
    const fallback = selectionFetcher();
    renderConnections((input, init) =>
      String(input).endsWith("/assets")
        ? Promise.resolve(errorResponse(409, "connection_not_ready"))
        : fallback(input, init),
    );
    expect(
      await screen.findByRole("button", { name: "Reconnect Meta" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Save selection" }),
    ).not.toBeInTheDocument();
  });

  it("does not send a mutation when token acquisition completes after navigation", async () => {
    let completeToken!: (token: string) => void;
    const token = new Promise<string>((resolve) => {
      completeToken = resolve;
    });
    const getToken = vi
      .fn<ClerkSession["getToken"]>()
      .mockResolvedValueOnce("context-token")
      .mockResolvedValueOnce("connections-token")
      .mockReturnValueOnce(token);
    const fetcher = vi.fn(mockFetcher("setup"));
    renderConnections(fetcher, { session: testSession({ getToken }) });
    fireEvent.click(
      await screen.findByRole("button", { name: "Connect Meta" }),
    );
    await waitFor(() => expect(getToken).toHaveBeenCalledTimes(3));
    fireEvent.click(screen.getByRole("link", { name: "Overview" }));
    await act(async () => completeToken("late-token"));
    expect(
      fetcher.mock.calls.some(([path]) => String(path).endsWith("/authorize")),
    ).toBe(false);
  });

  it("ignores a mutation's late 401 after navigating away", async () => {
    const pending = deferredResponse();
    const fallback = mockFetcher("setup");
    const fetcher = vi.fn<Fetch>((input, init) =>
      String(input).endsWith("/authorize")
        ? pending.promise
        : fallback(input, init),
    );
    const view = renderConnections(fetcher);
    fireEvent.click(
      await screen.findByRole("button", { name: "Connect Meta" }),
    );
    await waitFor(() =>
      expect(
        fetcher.mock.calls.some(([path]) =>
          String(path).endsWith("/authorize"),
        ),
      ).toBe(true),
    );
    fireEvent.click(screen.getByRole("link", { name: "Overview" }));
    await act(async () =>
      pending.resolve(errorResponse(401, "unauthenticated")),
    );
    expect(view.session.signOut).not.toHaveBeenCalled();
    expect(
      screen.getByRole("heading", { name: "Overview" }),
    ).toBeInTheDocument();
  });

  it("shows connected details, independent freshness, and active tracking", async () => {
    renderConnections(connectionsFetcher(connectedResponse()));
    const square = await screen.findByRole("region", { name: "Square" });
    expect(within(square).getByText("Connected")).toBeInTheDocument();
    expect(
      within(square).getByText("Pineapple Carpet Cleaning"),
    ).toBeInTheDocument();
    const meta = screen.getByRole("region", { name: "Meta" });
    expect(within(meta).getByText("Pineapple Ads")).toBeInTheDocument();
    expect(within(meta).getByText("Flywheel Purchases")).toBeInTheDocument();
    expect(within(meta).getByText("USD")).toBeInTheDocument();
    expect(within(meta).getByText("America/Denver")).toBeInTheDocument();
    expect(screen.getByText(/Active since/)).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /Connect/ }),
    ).not.toBeInTheDocument();
  });

  it.each(["not_started", "current", "stale", "failed"])(
    "shows %s independently of connected status",
    async (status) => {
      const response = connectedResponse();
      response.square.sync_status = status;
      response.meta.reporting_status = status;
      renderConnections(connectionsFetcher(response));
      const square = await screen.findByRole("region", { name: "Square" });
      const label = {
        not_started: "Not started",
        current: "Current",
        stale: "Stale",
        failed: "Failed",
      }[status]!;
      expect(within(square).getByText(label)).toBeInTheDocument();
      expect(
        within(screen.getByRole("region", { name: "Meta" })).getByText(label),
      ).toBeInTheDocument();
    },
  );

  it.each(["setup", "reauthorization"] as const)(
    "handles null details and %s actions",
    async (scenario) => {
      renderConnections(mockFetcher(scenario));
      const action = scenario === "setup" ? "Connect" : "Reconnect";
      expect(
        await screen.findByRole("button", { name: `${action} Square` }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: `${action} Meta` }),
      ).toBeInTheDocument();
      expect(screen.getByText("Inactive")).toBeInTheDocument();
      expect(screen.getAllByText("Not yet available").length).toBeGreaterThan(
        0,
      );
    },
  );

  it.each(["Square", "Meta"])(
    "navigates to the supplied %s authorization URL and prevents duplicate clicks",
    async (provider) => {
      const fallback = mockFetcher("setup");
      const pending = deferredResponse();
      const fetcher = vi.fn<Fetch>((input, init) =>
        String(input).endsWith("/authorize")
          ? pending.promise
          : fallback(input, init),
      );
      const view = renderConnections(fetcher);
      const button = await screen.findByRole("button", {
        name: `Connect ${provider}`,
      });
      fireEvent.click(button);
      expect(button).toBeDisabled();
      fireEvent.click(button);
      await screen.findByText("Preparing authorization…");
      await act(async () =>
        pending.resolve(
          jsonResponse({
            authorization_url: "https://provider.example/authorize?opaque=123",
          }),
        ),
      );
      await waitFor(() =>
        expect(view.authorizeNavigation).toHaveBeenCalledWith(
          "https://provider.example/authorize?opaque=123",
        ),
      );
      expect(
        fetcher.mock.calls.filter(([path]) =>
          String(path).endsWith("/authorize"),
        ),
      ).toHaveLength(1);
    },
  );

  it("retries provider authorization failure", async () => {
    const view = renderConnections(mockFetcher("provider-unavailable"));
    fireEvent.click(
      await screen.findByRole("button", { name: "Connect Square" }),
    );
    expect(
      await screen.findByText(/provider is temporarily unavailable/),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Connect Square" }));
    await waitFor(() =>
      expect(view.authorizeNavigation).toHaveBeenCalledOnce(),
    );
  });

  it.each([
    [
      "?provider=square&result=connected",
      "Returned from Square authorization.",
    ],
    ["?provider=meta&result=authorized", "Returned from Meta authorization."],
    [
      "?provider=square&result=failed&code=authorization_failed",
      "Square authorization was not completed.",
    ],
    [
      "?provider=meta&result=failed&code=authorization_failed",
      "Meta authorization was not completed.",
    ],
  ])("reloads authoritative state after %s", async (search, message) => {
    const fetcher = vi.fn(mockFetcher("setup"));
    renderConnections(fetcher, { search });
    expect(await screen.findByText(new RegExp(message))).toBeInTheDocument();
    expect(
      await screen.findByRole("button", { name: "Connect Meta" }),
    ).toBeInTheDocument();
    expect(
      fetcher.mock.calls.some(([path]) => path === "/api/v1/connections"),
    ).toBe(true);
  });

  it("does not display arbitrary callback error content", async () => {
    renderConnections(mockFetcher("setup"), {
      search: "?provider=meta&result=failed&code=secret-provider-error",
    });
    await screen.findByRole("button", { name: "Connect Meta" });
    expect(screen.queryByText(/secret-provider-error/)).not.toBeInTheDocument();
  });

  it("shows a safe read error and recovers without inventing connection state", async () => {
    const fallback = mockFetcher();
    let failed = false;
    renderConnections((input, init) => {
      if (input === "/api/v1/connections" && !failed) {
        failed = true;
        return Promise.resolve(errorResponse(503, "service_unavailable"));
      }
      return fallback(input, init);
    });
    fireEvent.click(
      await screen.findByRole("button", { name: "Retry connections" }),
    );
    expect(await screen.findByText("Flywheel Purchases")).toBeInTheDocument();
  });

  it("shows a safe decoding error rather than fake data", async () => {
    renderConnections(mockFetcher("malformed-response"));
    expect(
      await screen.findByText(/couldn't load a valid response/),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Square" }),
    ).not.toBeInTheDocument();
  });

  it("requires an account choice, sends only its ID, and displays the provisioned dataset", async () => {
    const fetcher = vi.fn(selectionFetcher());
    renderConnections(fetcher);
    const account = await screen.findByLabelText("Ad account");
    expect(
      screen.getByRole("button", { name: "Save selection" }),
    ).toBeDisabled();
    fireEvent.change(account, { target: { value: "act_123" } });
    expect(screen.queryByLabelText("Dataset")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Save selection" }));
    expect(
      await screen.findByText("Meta selection saved."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Save selection" }),
    ).not.toBeInTheDocument();
    const call = fetcher.mock.calls.find(([path]) =>
      String(path).endsWith("/selection"),
    )!;
    expect(JSON.parse(String(call[1]?.body))).toEqual({
      ad_account_id: "act_123",
    });
  });

  it("explains empty ad accounts and disables save", async () => {
    const fallback = selectionFetcher();
    renderConnections((input, init) =>
      String(input).endsWith("/assets")
        ? Promise.resolve(jsonResponse({ ad_accounts: [] }))
        : fallback(input, init),
    );
    expect(await screen.findByText(/No selectable/)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Save selection" }),
    ).toBeDisabled();
  });

  it("automatically sets up the sole account, shows progress, and ignores parent rerenders", async () => {
    const pending = deferredResponse();
    const fallback = mockFetcher("single-account");
    const fetcher = vi.fn<Fetch>((input, init) =>
      String(input).endsWith("/selection")
        ? pending.promise
        : fallback(input, init),
    );
    const session = testSession();
    const view = renderConnections(fetcher, { session });
    expect(
      await screen.findByText("Finishing Meta setup…"),
    ).toBeInTheDocument();
    expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
    view.rerender(
      <App fetcher={fetcher} session={session} signIn={<p>Clerk sign in</p>} />,
    );
    await waitFor(() =>
      expect(
        fetcher.mock.calls.filter(([path]) =>
          String(path).endsWith("/selection"),
        ),
      ).toHaveLength(1),
    );
    await act(async () =>
      pending.resolve(errorResponse(503, "provider_unavailable")),
    );
    expect(
      await screen.findByRole("button", { name: "Retry setup" }),
    ).toBeInTheDocument();
  });

  it("retries saved delivery setup without login or dataset selection", async () => {
    const fetcher = vi.fn(mockFetcher("delivery-authorization"));
    renderConnections(fetcher);
    fireEvent.click(await screen.findByRole("button", { name: "Retry setup" }));
    expect(
      await screen.findByText("Meta selection saved."),
    ).toBeInTheDocument();
    const writes = fetcher.mock.calls.filter(([path]) =>
      String(path).endsWith("/selection"),
    );
    expect(writes).toHaveLength(2);
    for (const [, init] of writes)
      expect(JSON.parse(String(init?.body))).toEqual({
        ad_account_id: "act_123",
      });
    expect(
      fetcher.mock.calls.some(([path]) =>
        /\/(authorize|assets)$/.test(String(path)),
      ),
    ).toBe(false);
    expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
    expect(screen.getByText("Flywheel Purchases")).toBeInTheDocument();
  });

  it("offers reconnect when the saved setup account is inaccessible", async () => {
    const fallback = mockFetcher("delivery-authorization");
    renderConnections((input, init) =>
      String(input).endsWith("/selection")
        ? Promise.resolve(errorResponse(409, "asset_unavailable"))
        : fallback(input, init),
    );
    expect(
      await screen.findByRole("button", { name: "Reconnect Meta" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Retry setup" }),
    ).not.toBeInTheDocument();
  });

  it("does not rerun setup for an already connected account", async () => {
    const fetcher = vi.fn(mockFetcher());
    renderConnections(fetcher);
    await screen.findByText("Flywheel Purchases");
    expect(
      fetcher.mock.calls.some(([path]) =>
        /\/(selection|assets)$/.test(String(path)),
      ),
    ).toBe(false);
  });

  it("ignores an automatic setup result after leaving Connections", async () => {
    const pending = deferredResponse();
    const fallback = mockFetcher("single-account");
    const fetcher = vi.fn<Fetch>((input, init) =>
      String(input).endsWith("/selection")
        ? pending.promise
        : fallback(input, init),
    );
    const view = renderConnections(fetcher);
    await screen.findByText("Finishing Meta setup…");
    await waitFor(() =>
      expect(
        fetcher.mock.calls.some(([path]) =>
          String(path).endsWith("/selection"),
        ),
      ).toBe(true),
    );
    fireEvent.click(screen.getByRole("link", { name: "Overview" }));
    await act(async () =>
      pending.resolve(errorResponse(401, "unauthenticated")),
    );
    expect(view.session.signOut).not.toHaveBeenCalled();
    expect(
      screen.getByRole("heading", { name: "Overview" }),
    ).toBeInTheDocument();
  });

  it.each([
    [409, "connection_not_ready", /needs to be reconnected/],
    [409, "asset_unavailable", /no longer available/],
    [400, "invalid_request", /not accepted/],
    [503, "provider_unavailable", /temporarily unavailable/],
  ] as const)("handles selection %s %s", async (status, code, message) => {
    renderConnections(
      selectionFetcher(async () => errorResponse(status, code)),
    );
    await chooseAssets();
    fireEvent.click(screen.getByRole("button", { name: "Save selection" }));
    expect(await screen.findByText(message)).toBeInTheDocument();
    if (code === "connection_not_ready")
      expect(
        screen.getByRole("button", { name: "Reconnect Meta" }),
      ).toBeInTheDocument();
    if (code === "asset_unavailable") {
      fireEvent.click(screen.getByRole("button", { name: "Reload choices" }));
      await waitFor(() =>
        expect(screen.getByLabelText("Ad account")).toHaveValue(""),
      );
      expect(
        screen.getByRole("button", { name: "Save selection" }),
      ).toBeDisabled();
    }
    if (code === "invalid_request")
      expect(screen.getByLabelText("Ad account")).toHaveValue("act_123");
  });

  it("retries a failed asset read and prompts reconnect for lost access", async () => {
    const fallback = selectionFetcher();
    let attempts = 0;
    renderConnections((input, init) => {
      if (String(input).endsWith("/assets") && attempts++ === 0)
        return Promise.resolve(errorResponse(503, "provider_unavailable"));
      return fallback(input, init);
    });
    fireEvent.click(
      await screen.findByRole("button", { name: "Reload choices" }),
    );
    expect(await screen.findByLabelText("Ad account")).toBeInTheDocument();
  });

  it("preserves a confirmed save when the following connection read fails", async () => {
    const response = connectedResponse();
    const fallback = selectionFetcher();
    let saved = false;
    renderConnections((input, init) => {
      if (String(input).endsWith("/selection")) {
        saved = true;
        return Promise.resolve(
          jsonResponse({
            status: "connected",
            ad_account: response.meta.ad_account,
            dataset: response.meta.dataset,
          }),
        );
      }
      if (input === "/api/v1/connections" && saved)
        return Promise.resolve(errorResponse(503, "service_unavailable"));
      return fallback(input, init);
    });
    await chooseAssets();
    fireEvent.click(screen.getByRole("button", { name: "Save selection" }));
    expect(
      await screen.findByText("Meta selection saved."),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("button", { name: "Retry connections" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Flywheel Purchases")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Save selection" }),
    ).not.toBeInTheDocument();
  });

  it.each([401, 403])(
    "removes protected content for a current %s",
    async (status) => {
      const fallback = mockFetcher();
      renderConnections((input, init) =>
        input === "/api/v1/connections"
          ? Promise.resolve(
              errorResponse(
                status,
                status === 401 ? "unauthenticated" : "forbidden",
              ),
            )
          : fallback(input, init),
      );
      expect(
        await screen.findByText(
          status === 401
            ? "Clerk sign in"
            : "Your account does not have access to an active organization.",
        ),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("heading", { name: "Connections" }),
      ).not.toBeInTheDocument();
    },
  );

  it("ignores an old identity's connection 401", async () => {
    const pending = deferredResponse();
    const fallback = mockFetcher();
    const first = testSession();
    const second = testSession({
      identityKey: "new-session:new-org",
      getToken: vi.fn(async () => "new-token"),
    });
    const fetcher = vi.fn<Fetch>((input, init) =>
      input === "/api/v1/connections" &&
      new Headers(init?.headers).get("Authorization") ===
        "Bearer test-clerk-token"
        ? pending.promise
        : fallback(input, init),
    );
    const view = renderConnections(fetcher, { session: first });
    await waitFor(() =>
      expect(
        fetcher.mock.calls.some(([path]) => path === "/api/v1/connections"),
      ).toBe(true),
    );
    view.rerender(
      <App session={second} fetcher={fetcher} signIn={<p>Clerk sign in</p>} />,
    );
    await screen.findByText("Flywheel Purchases");
    await act(async () =>
      pending.resolve(errorResponse(401, "unauthenticated")),
    );
    expect(first.signOut).not.toHaveBeenCalled();
    expect(second.signOut).not.toHaveBeenCalled();
    expect(screen.getByText("Flywheel Purchases")).toBeInTheDocument();
  });

  it.each(["navigate", "sign-out"])(
    "ignores an authorization response after %s",
    async (action) => {
      const pending = deferredResponse();
      const fallback = mockFetcher("setup");
      const fetcher = vi.fn<Fetch>((input, init) =>
        String(input).endsWith("/authorize")
          ? pending.promise
          : fallback(input, init),
      );
      const view = renderConnections(fetcher);
      fireEvent.click(
        await screen.findByRole("button", { name: "Connect Meta" }),
      );
      await waitFor(() =>
        expect(
          fetcher.mock.calls.some(([path]) =>
            String(path).endsWith("/authorize"),
          ),
        ).toBe(true),
      );
      if (action === "navigate")
        fireEvent.click(screen.getByRole("link", { name: "Overview" }));
      else fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
      await act(async () =>
        pending.resolve(
          jsonResponse({
            authorization_url: "https://provider.example/authorize",
          }),
        ),
      );
      expect(view.authorizeNavigation).not.toHaveBeenCalled();
    },
  );

  it("preserves range query parameters, supports back navigation, and focuses the new heading", async () => {
    renderConnections(mockFetcher(), {
      search: "?start_date=2026-09-01&end_date=2026-09-30",
    });
    await screen.findByText("Flywheel Purchases");
    fireEvent.click(screen.getByRole("link", { name: "Overview" }));
    expect(window.location.search).toContain("start_date=2026-09-01");
    expect(screen.getByRole("heading", { name: "Overview" })).toHaveFocus();
    await act(async () => {
      window.history.back();
    });
    expect(
      await screen.findByRole("heading", { name: "Connections" }),
    ).toHaveFocus();
    expect(await screen.findByText("Flywheel Purchases")).toBeInTheDocument();
  });
});
