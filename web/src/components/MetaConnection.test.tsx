import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { StrictMode } from "react";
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
const account = {
  id: "act_123",
  name: "Pineapple Ads",
  currency: "USD",
  timezone: "America/Denver",
};
const otherAccount = { ...account, id: "act_456", name: "Other Ads" };
const connected = {
  status: "connected",
  ad_account: account,
  dataset: { id: "888", name: "Flywheel Purchases" },
};
const deliveryReady = {
  ...connected,
  status: "delivery_authorization_required",
};

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function metaNetwork({
  accounts = [account],
  alreadyConnected = false,
  select = async () => json(connected),
}: {
  accounts?: (typeof account)[];
  alreadyConnected?: boolean;
  select?: Fetch;
} = {}) {
  return vi.fn<Fetch>(async (input, init) => {
    if (input === "/api/v1/connections") {
      return json({
        meta: alreadyConnected
          ? connected
          : { status: "selection_required", ad_account: null, dataset: null },
      });
    }
    if (input === "/api/v1/connections/meta/assets") {
      return json({ ad_accounts: accounts });
    }
    if (input === "/api/v1/connections/meta/selection") {
      return select(input, init);
    }
    throw new Error(`Unexpected request: ${input}`);
  });
}

it("automatically finishes setup for the sole authorized account without a picker", async () => {
  let finishSetup!: (response: Response) => void;
  const setupResponse = new Promise<Response>((resolve) => {
    finishSetup = resolve;
  });
  const select = vi.fn<Fetch>(() => setupResponse);
  render(
    <StrictMode>
      <MetaConnection fetcher={metaNetwork({ select })} session={session} />
    </StrictMode>,
  );
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Finishing Meta setup for Pineapple Ads",
  );
  expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "Continue" }),
  ).not.toBeInTheDocument();
  expect(screen.queryByText(/^Connected to/)).not.toBeInTheDocument();
  expect(select).toHaveBeenCalledExactlyOnceWith(
    "/api/v1/connections/meta/selection",
    expect.objectContaining({
      method: "PUT",
      body: '{"ad_account_id":"act_123"}',
    }),
  );
  finishSetup(json(connected));
  expect(
    await screen.findByText(
      "Connected to Pineapple Ads using Flywheel Purchases.",
    ),
  ).toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "Continue with Meta" }),
  ).not.toBeInTheDocument();
});

it("retries token provisioning with the saved ad account without another login", async () => {
  const fetcher = vi.fn<Fetch>(async (input) => {
    if (input === "/api/v1/connections") return json({ meta: deliveryReady });
    if (input === "/api/v1/connections/meta/selection") return json(connected);
    throw new Error(`Unexpected request: ${input}`);
  });
  render(<MetaConnection fetcher={fetcher} session={session} />);
  expect(
    await screen.findByText(
      "Connected to Pineapple Ads using Flywheel Purchases.",
    ),
  ).toBeInTheDocument();
  await waitFor(() =>
    expect(fetcher).toHaveBeenCalledWith(
      "/api/v1/connections/meta/selection",
      expect.objectContaining({
        method: "PUT",
        body: '{"ad_account_id":"act_123"}',
      }),
    ),
  );
  expect(fetcher).not.toHaveBeenCalledWith(
    "/api/v1/connections/meta/authorize",
    expect.anything(),
  );
});

it("offers reconnection when a saved account can no longer finish setup", async () => {
  const fetcher = vi.fn<Fetch>(async (input) => {
    if (input === "/api/v1/connections") return json({ meta: deliveryReady });
    if (input === "/api/v1/connections/meta/selection") {
      return json({ error: "asset_unavailable" }, 409);
    }
    if (input === "/api/v1/connections/meta/authorize") {
      return json({ error: "provider_unavailable" }, 503);
    }
    throw new Error(`Unexpected request: ${input}`);
  });
  render(<MetaConnection fetcher={fetcher} session={session} />);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Could not finish Meta setup",
  );
  fireEvent.click(screen.getByRole("button", { name: "Reconnect Meta" }));
  await waitFor(() =>
    expect(fetcher).toHaveBeenCalledWith(
      "/api/v1/connections/meta/authorize",
      expect.objectContaining({ method: "POST" }),
    ),
  );
});

it("asks which account to use when multiple accounts were authorized", async () => {
  const select = vi.fn<Fetch>(async () =>
    json({ ...connected, ad_account: otherAccount }),
  );
  render(
    <MetaConnection
      fetcher={metaNetwork({ accounts: [account, otherAccount], select })}
      session={session}
    />,
  );
  const picker = await screen.findByLabelText("Ad account");
  expect(select).not.toHaveBeenCalled();
  expect(screen.queryByLabelText("Dataset")).not.toBeInTheDocument();
  expect(
    screen.getByText(/You granted access to multiple ad accounts/),
  ).toBeInTheDocument();
  fireEvent.change(picker, { target: { value: "act_456" } });
  fireEvent.click(screen.getByRole("button", { name: "Continue" }));
  expect(
    await screen.findByText("Connected to Other Ads using Flywheel Purchases."),
  ).toBeInTheDocument();
  expect(select).toHaveBeenCalledExactlyOnceWith(
    "/api/v1/connections/meta/selection",
    expect.objectContaining({
      method: "PUT",
      body: '{"ad_account_id":"act_456"}',
    }),
  );
});

it("lets the user retry failed automatic setup without choosing the account again", async () => {
  const select = vi
    .fn<Fetch>()
    .mockResolvedValueOnce(json({ error: "provider_unavailable" }, 503))
    .mockResolvedValueOnce(json(connected));
  render(
    <MetaConnection fetcher={metaNetwork({ select })} session={session} />,
  );
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Could not finish Meta setup",
  );
  expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
  expect(screen.queryByText(/^Connected to/)).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  expect(
    await screen.findByText(
      "Connected to Pineapple Ads using Flywheel Purchases.",
    ),
  ).toBeInTheDocument();
  expect(select).toHaveBeenCalledTimes(2);
  for (const [, init] of select.mock.calls) {
    expect(init?.body).toBe('{"ad_account_id":"act_123"}');
  }
});

it("does not start setup when no accounts are available", async () => {
  const select = vi.fn<Fetch>();
  render(
    <MetaConnection
      fetcher={metaNetwork({ accounts: [], select })}
      session={session}
    />,
  );
  expect(
    await screen.findByText(
      "No ad accounts are available for this Meta business.",
    ),
  ).toBeInTheDocument();
  expect(select).not.toHaveBeenCalled();
});

it("does not repeat dataset setup when reopening a connected account", async () => {
  const fetcher = metaNetwork({ alreadyConnected: true });
  const view = render(<MetaConnection fetcher={fetcher} session={session} />);
  expect(
    await screen.findByText(
      "Connected to Pineapple Ads using Flywheel Purchases.",
    ),
  ).toBeInTheDocument();
  view.unmount();
  render(<MetaConnection fetcher={fetcher} session={session} />);
  expect(
    await screen.findByText(
      "Connected to Pineapple Ads using Flywheel Purchases.",
    ),
  ).toBeInTheDocument();
  await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(2));
  expect(
    fetcher.mock.calls.every(([path]) => path === "/api/v1/connections"),
  ).toBe(true);
});
