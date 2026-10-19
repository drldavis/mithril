import { fireEvent, render, screen } from "@testing-library/react";
import { vi } from "vitest";
import { Website } from "./Website";

describe("Public homepage", () => {
  beforeEach(() => window.history.replaceState(null, "", "/"));

  it("shows the landing page without authentication", () => {
    render(<Website />);
    expect(
      screen.getByRole("heading", { name: /Which leads became customers/ }),
    ).toBeVisible();
    expect(
      screen.getByRole("region", { name: "Example lead outcomes" }),
    ).toBeVisible();
    expect(screen.getByText("$8,160")).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Notify me at launch" }),
    ).toBeVisible();
  });

  afterEach(() => vi.unstubAllGlobals());

  it("saves the email and confirms signup only after the server responds", async () => {
    let complete!: (response: Response) => void;
    const fetcher = vi.fn(
      () =>
        new Promise<Response>((resolve) => {
          complete = resolve;
        }),
    );
    vi.stubGlobal("fetch", fetcher);
    render(<Website />);
    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "person@example.com" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Notify me at launch" }),
    );
    expect(screen.getByRole("button", { name: "Saving…" })).toBeDisabled();
    expect(screen.getByRole("status")).not.toHaveTextContent(
      "You’re on the list",
    );
    expect(fetcher).toHaveBeenCalledWith("/api/v1/waitlist", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ email: "person@example.com" }),
    });
    complete(new Response(null, { status: 204 }));
    expect(
      await screen.findByRole("button", { name: "You’re on the list!" }),
    ).toBeVisible();
    expect(screen.getByRole("status")).toHaveTextContent(
      "You’re on the list! We’ll email you when Flywheel launches.",
    );
    expect(screen.getByLabelText("Email address")).toHaveValue("");
    fireEvent.change(screen.getByLabelText("Email address"), {
      target: { value: "another@example.com" },
    });
    expect(
      screen.getByRole("button", { name: "Notify me at launch" }),
    ).toBeVisible();
  });

  it.each([400, 503, "network"])(
    "retains the email and allows retry after %s",
    async (failure) => {
      const fetcher = vi.fn();
      if (failure === "network")
        fetcher.mockRejectedValueOnce(new Error("offline"));
      else
        fetcher.mockResolvedValueOnce(
          new Response(null, { status: Number(failure) }),
        );
      fetcher.mockResolvedValueOnce(new Response(null, { status: 204 }));
      vi.stubGlobal("fetch", fetcher);
      render(<Website />);
      fireEvent.change(screen.getByLabelText("Email address"), {
        target: { value: "person@example.com" },
      });
      fireEvent.click(
        screen.getByRole("button", { name: "Notify me at launch" }),
      );
      expect(
        await screen.findByText(
          failure === 400
            ? "Please enter a valid email address."
            : "We couldn’t save your email. Please try again.",
        ),
      ).toBeVisible();
      expect(screen.getByLabelText("Email address")).toHaveValue(
        "person@example.com",
      );
      fireEvent.click(
        screen.getByRole("button", { name: "Notify me at launch" }),
      );
      expect(
        await screen.findByRole("button", { name: "You’re on the list!" }),
      ).toBeVisible();
    },
  );
});
