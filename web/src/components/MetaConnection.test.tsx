import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { vi } from "vitest";
import type { Fetch } from "../api/MeApi";
import type { ClerkSession } from "../auth/ClerkSession";
import { MetaConnection } from "./MetaConnection";

const session: ClerkSession = {
  identityKey: "test",
  isLoaded: true,
  isSignedIn: true,
  organizationAccess: "ready",
  getToken: async () => "session-token",
  signOut: async () => undefined,
};

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

it("offers only ad accounts and sends only the selected account ID", async () => {
  let selected = false;
  const fetcher = vi.fn<Fetch>(async (input, init) => {
    if (input === "/api/v1/connections") {
      return json({
        meta: {
          status: selected ? "connected" : "selection_required",
          ad_account: selected
            ? {
                id: "act_123",
                name: "Pineapple Ads",
                currency: "USD",
                timezone: "America/Denver",
              }
            : null,
          dataset: selected ? { id: "888", name: "Flywheel Purchases" } : null,
        },
      });
    }
    if (input === "/api/v1/connections/meta/assets") {
      return json({
        ad_accounts: [
          {
            id: "act_123",
            name: "Pineapple Ads",
            currency: "USD",
            timezone: "America/Denver",
          },
        ],
      });
    }
    if (input === "/api/v1/connections/meta/selection") {
      expect(init?.method).toBe("PUT");
      expect(init?.body).toBe('{"ad_account_id":"act_123"}');
      selected = true;
      return json({
        status: "connected",
        ad_account: {
          id: "act_123",
          name: "Pineapple Ads",
          currency: "USD",
          timezone: "America/Denver",
        },
        dataset: { id: "888", name: "Flywheel Purchases" },
      });
    }
    throw new Error(`Unexpected request: ${input}`);
  });
  render(<MetaConnection fetcher={fetcher} session={session} />);
  expect(await screen.findByLabelText("Ad account")).toBeInTheDocument();
  expect(screen.queryByLabelText("Dataset")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Continue" }));
  expect(
    await screen.findByText(
      "Connected to Pineapple Ads using Flywheel Purchases.",
    ),
  ).toBeInTheDocument();
  await waitFor(() =>
    expect(fetcher).toHaveBeenCalledWith(
      "/api/v1/connections/meta/selection",
      expect.anything(),
    ),
  );
});
