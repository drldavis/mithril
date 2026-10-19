import { act, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, vi } from "vitest";
import { mockFetcher } from "../test/http";
import { ClerkApplication } from "./ClerkApplication";

const clerk = vi.hoisted(() => ({
  useAuth: vi.fn(),
  useClerk: vi.fn(),
  useOrganizationList: vi.fn(),
}));
const setActive = vi.fn(async () => undefined);

vi.mock("@clerk/react", () => ({
  SignIn: () => "Clerk sign in",
  useAuth: clerk.useAuth,
  useClerk: clerk.useClerk,
  useOrganizationList: clerk.useOrganizationList,
}));

describe("ClerkApplication", () => {
  const getToken = vi.fn(async () => "clerk-session-token");
  const signOut = vi.fn(async () => undefined);
  const fetcher = vi.fn<typeof fetch>();

  beforeEach(() => {
    window.history.replaceState(null, "", "/app");
    clerk.useAuth.mockReturnValue({
      getToken,
      isLoaded: true,
      isSignedIn: true,
      orgId: null,
      sessionId: "session-current",
      userId: "user-current",
    });
    clerk.useClerk.mockReturnValue({ signOut });
    fetcher.mockRejectedValue(new Error("The protected API should not run"));
    vi.stubGlobal("fetch", fetcher);
  });

  afterEach(() => {
    window.history.replaceState(null, "", "/app");
    vi.clearAllMocks();
    vi.unstubAllGlobals();
  });

  it("automatically activates the user's sole organization", async () => {
    clerk.useOrganizationList.mockReturnValue(
      organizationList([membership("organization-current")]),
    );

    render(<ClerkApplication />);

    await waitFor(() =>
      expect(setActive).toHaveBeenCalledWith({
        organization: "organization-current",
      }),
    );
    expect(screen.getByText("Loading your business…")).toBeInTheDocument();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("reactivates the sole organization if Clerk later clears it", async () => {
    let activeOrganizationId: string | null = null;
    clerk.useAuth.mockImplementation(() => ({
      getToken,
      isLoaded: true,
      isSignedIn: true,
      orgId: activeOrganizationId,
      sessionId: "session-current",
      userId: "user-current",
    }));
    clerk.useOrganizationList.mockReturnValue(
      organizationList([membership("organization-current")]),
    );
    const response = new Response(
      JSON.stringify({
        user: { id: "fd54e220-0a66-46f0-8c5e-027a3bb0b8e5" },
        tenant: {
          id: "b7e74a9b-392f-43d8-8659-181105614297",
          name: "Dev",
        },
      }),
      { status: 200, headers: { "Content-Type": "application/json" } },
    );
    const fallback = mockFetcher();
    fetcher.mockImplementation((input, init) =>
      String(input) === "/api/v1/me"
        ? Promise.resolve(response.clone())
        : fallback(input, init),
    );
    const rendered = render(<ClerkApplication />);
    await waitFor(() => expect(setActive).toHaveBeenCalledTimes(1));

    activeOrganizationId = "organization-current";
    rendered.rerender(<ClerkApplication />);
    expect(
      await screen.findByRole("heading", { name: "Dev" }),
    ).toBeInTheDocument();

    activeOrganizationId = null;
    rendered.rerender(<ClerkApplication />);
    await waitFor(() => expect(setActive).toHaveBeenCalledTimes(2));
    expect(
      fetcher.mock.calls.filter(([path]) => String(path) === "/api/v1/me"),
    ).toHaveLength(1);
  });

  it("ignores an obsolete activation failure after a newer attempt starts", async () => {
    let activeOrganizationId: string | null = null;
    let rejectFirstActivation!: (reason: Error) => void;
    const firstActivation = new Promise<undefined>((_resolve, reject) => {
      rejectFirstActivation = reject;
    });
    const secondActivation = new Promise<undefined>(() => undefined);
    setActive
      .mockImplementationOnce(() => firstActivation)
      .mockImplementationOnce(() => secondActivation);
    clerk.useAuth.mockImplementation(() => ({
      getToken,
      isLoaded: true,
      isSignedIn: true,
      orgId: activeOrganizationId,
      sessionId: "session-current",
      userId: "user-current",
    }));
    clerk.useOrganizationList.mockReturnValue(
      organizationList([membership("organization-current")]),
    );
    const rendered = render(<ClerkApplication />);
    await waitFor(() => expect(setActive).toHaveBeenCalledTimes(1));

    activeOrganizationId = "organization-current";
    rendered.rerender(<ClerkApplication />);
    activeOrganizationId = null;
    rendered.rerender(<ClerkApplication />);
    await waitFor(() => expect(setActive).toHaveBeenCalledTimes(2));

    await act(async () => {
      rejectFirstActivation(new Error("obsolete Clerk request failed"));
      await Promise.resolve();
    });
    expect(screen.getByText("Loading your business…")).toBeInTheDocument();
    expect(
      screen.queryByText(
        "Mithril couldn't activate your organization. Please try again later.",
      ),
    ).not.toBeInTheDocument();
  });

  it("denies access when the user has no organization", () => {
    clerk.useOrganizationList.mockReturnValue(organizationList([]));

    render(<ClerkApplication />);

    expect(
      screen.getByText("Your account does not have access to an organization."),
    ).toBeInTheDocument();
    expect(setActive).not.toHaveBeenCalled();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("denies access when the user belongs to multiple organizations", () => {
    clerk.useOrganizationList.mockReturnValue(
      organizationList([
        membership("organization-first"),
        membership("organization-second"),
      ]),
    );

    render(<ClerkApplication />);

    expect(
      screen.getByText(
        "Mithril does not support accounts that belong to multiple organizations yet.",
      ),
    ).toBeInTheDocument();
    expect(setActive).not.toHaveBeenCalled();
    expect(fetcher).not.toHaveBeenCalled();
  });
});

function membership(organizationId: string) {
  return { organization: { id: organizationId } };
}

function organizationList(data: ReturnType<typeof membership>[]) {
  return {
    isLoaded: true,
    setActive,
    userMemberships: {
      count: data.length,
      data,
      isError: false,
      isLoading: false,
    },
  };
}
