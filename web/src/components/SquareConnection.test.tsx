import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, vi } from "vitest";
import type { Fetch } from "../api/MeApi";
import type { ClerkSession } from "../auth/ClerkSession";
import { SquareConnection } from "./SquareConnection";

const session: ClerkSession = {
  identityKey: "test",
  isLoaded: true,
  isSignedIn: true,
  organizationAccess: "ready",
  getToken: async () => "session-token",
  signOut: async () => undefined,
};

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status });
}

function browser(search = "") {
  const assign = vi.fn();
  vi.stubGlobal(
    "window",
    new Proxy(window, {
      get(target, property) {
        if (property === "location") return { search, assign };
        return Reflect.get(target, property);
      },
    }),
  );
  return assign;
}

afterEach(() => vi.unstubAllGlobals());

it("starts OAuth with an authenticated empty request and redirects to Square", async () => {
  const assign = browser();
  let finish!: (response: Response) => void;
  const authorization = new Promise<Response>((resolve) => {
    finish = resolve;
  });
  const fetcher = vi.fn<Fetch>(async (path) => {
    if (path === "/api/v1/connections") {
      return json({ square: { status: "disconnected", merchant_name: null } });
    }
    if (path === "/api/v1/connections/square/authorize") return authorization;
    throw new Error(`Unexpected request: ${path}`);
  });
  render(<SquareConnection session={session} fetcher={fetcher} />);
  const button = await screen.findByRole("button", { name: "Connect Square" });
  fireEvent.click(button);
  expect(button).toBeDisabled();
  await waitFor(() =>
    expect(fetcher).toHaveBeenCalledWith(
      "/api/v1/connections/square/authorize",
      expect.objectContaining({
        method: "POST",
        body: "{}",
        headers: {
          Authorization: "Bearer session-token",
          "Content-Type": "application/json",
        },
      }),
    ),
  );
  const url = "https://squareupsandbox.com/oauth2/authorize?state=test";
  finish(json({ authorization_url: url }));
  await waitFor(() => expect(assign).toHaveBeenCalledWith(url));
});

it.each(["connected", "needs_reauthorization"])(
  "offers reconnection for %s and allows retry after failure",
  async (status) => {
    const assign = browser();
    const fetcher = vi.fn<Fetch>(async (path) => {
      if (path === "/api/v1/connections")
        return json({ square: { status, merchant_name: "Test Seller" } });
      return json({}, 503);
    });
    render(<SquareConnection session={session} fetcher={fetcher} />);
    const button = await screen.findByRole("button", {
      name: "Reconnect Square",
    });
    if (status === "connected")
      expect(screen.getByText("Connected to Test Seller.")).toBeInTheDocument();
    else
      expect(
        screen.getByText(/Square access needs to be renewed/),
      ).toBeInTheDocument();
    fireEvent.click(button);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not start Square authorization",
    );
    expect(button).toBeEnabled();
    expect(assign).not.toHaveBeenCalled();
  },
);

it("retries a failed status read", async () => {
  const fetcher = vi
    .fn<Fetch>()
    .mockResolvedValueOnce(json({}, 503))
    .mockResolvedValueOnce(
      json({ square: { status: "disconnected", merchant_name: null } }),
    );
  render(<SquareConnection session={session} fetcher={fetcher} />);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Could not load Square connection",
  );
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  expect(
    await screen.findByRole("button", { name: "Connect Square" }),
  ).toBeEnabled();
});

it("shows a failed callback without hiding the existing connection", async () => {
  browser("?provider=square&result=failed&code=authorization_failed");
  const fetcher: Fetch = async () =>
    json({ square: { status: "connected", merchant_name: "Test Seller" } });
  render(<SquareConnection session={session} fetcher={fetcher} />);
  expect(
    await screen.findByText("Connected to Test Seller."),
  ).toBeInTheDocument();
  expect(screen.getByRole("alert")).toHaveTextContent(
    "Square authorization was not completed",
  );
});
