import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, vi } from "vitest";
import { App } from "./App";
import type { Fetch } from "./api/MeApi";
import type { ClerkSession } from "./auth/ClerkSession";

import { mockFetcher } from "./test/http";
const reportingFallback = mockFetcher();
beforeEach(() => window.history.replaceState(null, "", "/app"));
afterEach(() => window.history.replaceState(null, "", "/app"));

describe("App", () => {
  it("shows a stable loading state while Clerk loads", () => {
    const fetcher = vi.fn<Fetch>();
    render(
      <App
        fetcher={fetcher}
        session={testSession({ isLoaded: false, isSignedIn: false })}
        signIn={<p>Clerk sign in</p>}
      />,
    );

    expect(screen.getByText("Loading Mithril…")).toBeInTheDocument();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("shows Clerk sign-in without calling the protected API", () => {
    const fetcher = vi.fn<Fetch>();
    render(
      <App
        fetcher={fetcher}
        session={testSession({ isSignedIn: false })}
        signIn={<p>Clerk sign in</p>}
      />,
    );

    expect(screen.getByText("Clerk sign in")).toBeInTheDocument();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("waits for the user's organization before calling the protected API", () => {
    const fetcher = vi.fn<Fetch>();
    renderApplication(fetcher, testSession({ organizationAccess: "loading" }));

    expect(screen.getByText("Loading your business…")).toBeInTheDocument();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("denies a user without an organization before calling the protected API", () => {
    const fetcher = vi.fn<Fetch>();
    renderApplication(fetcher, testSession({ organizationAccess: "missing" }));

    expect(
      screen.getByText("Your account does not have access to an organization."),
    ).toBeInTheDocument();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("denies a user with multiple organizations before calling the protected API", () => {
    const fetcher = vi.fn<Fetch>();
    renderApplication(fetcher, testSession({ organizationAccess: "multiple" }));

    expect(
      screen.getByText(
        "Mithril does not support accounts that belong to multiple organizations yet.",
      ),
    ).toBeInTheDocument();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("loads and renders the active tenant through the Effect client", async () => {
    const fetcher = responseFetcher(meResponse("Pineapple Carpet Cleaning"));
    renderApplication(fetcher);

    expect(
      await screen.findByRole("heading", {
        name: "Pineapple Carpet Cleaning",
      }),
    ).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledWith("/api/v1/me", {
      headers: { Authorization: "Bearer clerk-session-token" },
    });
  });

  it("returns an unauthenticated session to Clerk sign-in", async () => {
    const session = testSession();
    renderApplication(errorFetcher(401, "unauthenticated"), session);

    expect(await screen.findByText("Clerk sign in")).toBeInTheDocument();
    expect(session.signOut).toHaveBeenCalledOnce();
  });

  it("shows the unauthorized organization state for a forbidden response", async () => {
    renderApplication(errorFetcher(403, "forbidden"));

    expect(
      await screen.findByText(
        "Your account does not have access to an active organization.",
      ),
    ).toBeInTheDocument();
  });

  it("retries a temporary service failure", async () => {
    let attempts = 0;
    const fetcher = vi.fn<Fetch>((input, init) => {
      if (String(input) !== "/api/v1/me") return reportingFallback(input, init);
      return Promise.resolve(
        ++attempts === 1
          ? errorResponse(503, "service_unavailable")
          : meResponse("Recovered Tenant"),
      );
    });
    renderApplication(fetcher);

    fireEvent.click(await screen.findByRole("button", { name: "Retry" }));

    expect(
      await screen.findByRole("heading", { name: "Recovered Tenant" }),
    ).toBeInTheDocument();
    expect(
      fetcher.mock.calls.filter(([path]) => String(path) === "/api/v1/me"),
    ).toHaveLength(2);
  });

  it("shows a safe failure for a malformed success response", async () => {
    renderApplication(responseFetcher(jsonResponse(200, { tenant: {} })));

    expect(
      await screen.findByText("Something went wrong. Please try again later."),
    ).toBeInTheDocument();
  });

  it("signs out through Clerk and clears the protected shell", async () => {
    const session = testSession();
    renderApplication(responseFetcher(meResponse("Pineapple")), session);
    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));

    await waitFor(() => expect(session.signOut).toHaveBeenCalledOnce());
    expect(await screen.findByText("Clerk sign in")).toBeInTheDocument();
  });

  it("keeps the session active and offers a retry when Clerk sign-out fails", async () => {
    const signOut = vi
      .fn<ClerkSession["signOut"]>()
      .mockRejectedValueOnce(new Error("Clerk unavailable"))
      .mockResolvedValueOnce(undefined);
    const session = testSession({ signOut });
    renderApplication(responseFetcher(meResponse("Pineapple")), session);
    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));

    expect(
      await screen.findByText("We couldn't sign you out. Please try again."),
    ).toBeInTheDocument();
    expect(screen.queryByText("Clerk sign in")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Retry sign out" }));
    expect(await screen.findByText("Clerk sign in")).toBeInTheDocument();
    expect(signOut).toHaveBeenCalledTimes(2);
  });

  it("reloads for an active identity change and ignores the obsolete response", async () => {
    const firstResponse = deferredResponse();
    const secondResponse = deferredResponse();
    const fetcher = vi.fn<Fetch>().mockImplementation((input, init) => {
      if (String(input) !== "/api/v1/me") return reportingFallback(input, init);
      const authorization = (init?.headers as Record<string, string>)[
        "Authorization"
      ];
      return authorization === "Bearer token-first"
        ? firstResponse.promise
        : secondResponse.promise;
    });
    const firstSession = testSession({
      identityKey: "session-first:org-first",
      getToken: vi.fn(async () => "token-first"),
    });
    const secondSession = testSession({
      identityKey: "session-second:org-second",
      getToken: vi.fn(async () => "token-second"),
    });
    const rendered = renderApplication(fetcher, firstSession);
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(1));

    rendered.rerender(
      <App
        fetcher={fetcher}
        session={secondSession}
        signIn={<p>Clerk sign in</p>}
      />,
    );
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(2));
    await act(async () => {
      secondResponse.resolve(meResponse("Tenant B"));
      await Promise.resolve();
    });
    expect(
      await screen.findByRole("heading", { name: "Tenant B" }),
    ).toBeInTheDocument();

    await act(async () => {
      firstResponse.resolve(meResponse("Tenant A"));
      await Promise.resolve();
    });
    expect(
      screen.getByRole("heading", { name: "Tenant B" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Tenant A" }),
    ).not.toBeInTheDocument();
  });

  it("does not let an obsolete 401 sign out the current identity", async () => {
    const firstResponse = deferredResponse();
    const secondResponse = deferredResponse();
    const fetcher = vi.fn<Fetch>().mockImplementation((input, init) => {
      if (String(input) !== "/api/v1/me") return reportingFallback(input, init);
      const authorization = (init?.headers as Record<string, string>)[
        "Authorization"
      ];
      return authorization === "Bearer token-first"
        ? firstResponse.promise
        : secondResponse.promise;
    });
    const firstSession = testSession({
      identityKey: "session-first:org-first",
      getToken: vi.fn(async () => "token-first"),
    });
    const secondSession = testSession({
      identityKey: "session-second:org-second",
      getToken: vi.fn(async () => "token-second"),
    });
    const rendered = renderApplication(fetcher, firstSession);
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(1));

    rendered.rerender(
      <App
        fetcher={fetcher}
        session={secondSession}
        signIn={<p>Clerk sign in</p>}
      />,
    );
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(2));
    await act(async () => {
      secondResponse.resolve(meResponse("Tenant B"));
      await Promise.resolve();
    });
    expect(
      await screen.findByRole("heading", { name: "Tenant B" }),
    ).toBeInTheDocument();

    await act(async () => {
      firstResponse.resolve(errorResponse(401, "unauthenticated"));
      await Promise.resolve();
    });
    expect(firstSession.signOut).not.toHaveBeenCalled();
    expect(secondSession.signOut).not.toHaveBeenCalled();
    expect(
      screen.getByRole("heading", { name: "Tenant B" }),
    ).toBeInTheDocument();
  });
});

function renderApplication(fetcher: Fetch, session = testSession()) {
  return render(
    <App fetcher={fetcher} session={session} signIn={<p>Clerk sign in</p>} />,
  );
}

function testSession(overrides: Partial<ClerkSession> = {}): ClerkSession {
  return {
    identityKey: "session-current:org-current",
    isLoaded: true,
    isSignedIn: true,
    organizationAccess: "ready",
    getToken: vi.fn(async () => "clerk-session-token"),
    signOut: vi.fn(async () => undefined),
    ...overrides,
  };
}

function deferredResponse() {
  let resolve!: (response: Response) => void;
  const promise = new Promise<Response>((complete) => {
    resolve = complete;
  });
  return { promise, resolve };
}

function responseFetcher(response: Response) {
  return vi.fn<Fetch>((input, init) =>
    String(input) === "/api/v1/me"
      ? Promise.resolve(response.clone())
      : reportingFallback(input, init),
  );
}

function errorFetcher(status: number, code: string) {
  return responseFetcher(errorResponse(status, code));
}

function meResponse(tenantName: string) {
  return jsonResponse(200, {
    user: { id: "fd54e220-0a66-46f0-8c5e-027a3bb0b8e5" },
    tenant: {
      id: "b7e74a9b-392f-43d8-8659-181105614297",
      name: tenantName,
    },
  });
}

function errorResponse(status: number, code: string) {
  return jsonResponse(status, {
    error: {
      code,
      message: "Safe message",
      request_id: "request_123",
    },
  });
}

function jsonResponse(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
