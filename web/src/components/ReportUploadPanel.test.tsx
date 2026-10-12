import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ReportUploadPanel } from "./ReportUploadPanel";
import { makeReportingApi } from "../api/ReportingApi";
import { Schema } from "effect";
import { SourcesSchema } from "../api/reportingSchemas";
import type { Fetch } from "../api/http";
import {
  deferredResponse,
  errorResponse,
  importResponse,
  jsonResponse,
  previewResponse,
  sourcesResponse,
} from "../test/http";
const accepted = {
  id: "import-one",
  kind: "leads",
  status: "queued",
  submitted_at: "2026-10-10T20:00:00Z",
};
function show(override?: Fetch, sources: unknown = sourcesResponse()) {
  const fetcher = vi.fn<Fetch>(async (input, init) => {
    if (override) return override(input, init);
    if (String(input).endsWith("preview"))
      return jsonResponse(previewResponse());
    if (init?.method === "POST") return jsonResponse(accepted, 202);
    return jsonResponse(importResponse());
  });
  const published = vi.fn();
  const auth = vi.fn(async () => undefined);
  const view = render(
    <ReportUploadPanel
      kind="leads"
      api={makeReportingApi(fetcher)}
      access={{ getToken: async () => "token", onAuthFailure: auth }}
      sources={Schema.decodeUnknownSync(SourcesSchema)(sources)}
      onPublished={published}
    />,
  );
  return { ...view, fetcher, published, auth };
}
async function selectAndReview(
  files = [new File(["lead rows"], "leads.csv", { type: "text/csv" })],
) {
  fireEvent.change(screen.getByLabelText("CSV files"), { target: { files } });
  for (const input of screen.getAllByLabelText("Export start date"))
    fireEvent.change(input, { target: { value: "2026-09-01" } });
  for (const input of screen.getAllByLabelText("Export end date"))
    fireEvent.change(input, { target: { value: "2026-09-30" } });
  const timezone = screen.queryByLabelText("Ad account timezone");
  if (timezone)
    fireEvent.change(timezone, { target: { value: "America/Denver" } });
  fireEvent.click(screen.getByRole("button", { name: "Review leads" }));
  await screen.findByRole("heading", { name: "Upload review" });
}
describe("Upload review and durable acceptance", () => {
  it("previews before submitting, focuses review, and distinguishes uploaded from matched", async () => {
    const { fetcher, published } = show();
    await selectAndReview();
    expect(fetcher).toHaveBeenCalledTimes(1);
    await waitFor(() =>
      expect(
        screen.getByRole("heading", { name: "Upload review" }),
      ).toHaveFocus(),
    );
    fireEvent.click(screen.getByRole("button", { name: "Confirm import" }));
    expect(await screen.findByText(/Upload complete/)).toHaveTextContent(
      "matching may still be processing",
    );
    expect(published).toHaveBeenCalledOnce();
  });
  it("does not submit a batch containing an invalid file", async () => {
    const body = previewResponse();
    show(async () =>
      jsonResponse({
        ...body,
        ready: false,
        preview_token: null,
        files: [
          body.files[0],
          {
            ...body.files[0],
            file_index: 1,
            filename: "bad.csv",
            errors: [
              {
                code: "invalid_row",
                message: "Export this file again.",
                row: 2,
                column: null,
              },
            ],
          },
        ],
      }),
    );
    await selectAndReview([
      new File(["a"], "leads.csv"),
      new File(["b"], "bad.csv"),
    ]);
    expect(
      screen.getByText("Row 2: Export this file again."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Confirm import" }),
    ).not.toBeInTheDocument();
  });
  it("invalidates the review after editing dates, removing or replacing files", async () => {
    const { fetcher } = show();
    await selectAndReview();
    fireEvent.change(screen.getByLabelText("Export start date"), {
      target: { value: "2026-09-02" },
    });
    expect(
      screen.queryByRole("button", { name: "Confirm import" }),
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Review leads" }));
    await screen.findByRole("button", { name: "Confirm import" });
    fireEvent.click(screen.getByRole("button", { name: "Remove leads.csv" }));
    expect(
      screen.queryByRole("button", { name: "Confirm import" }),
    ).not.toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(2);
  });
  it("cancel discards local selection without changing saved uploads", async () => {
    const { fetcher } = show();
    await selectAndReview();
    fireEvent.click(screen.getByRole("button", { name: "Cancel upload" }));
    expect(
      screen.queryByRole("button", { name: "Confirm import" }),
    ).not.toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(
      screen.getByText("Last uploaded: Not uploaded yet"),
    ).toBeInTheDocument();
  });
  it("blocks double submission and safely retries a lost response with the same files, token and key", async () => {
    const attempts: RequestInit[] = [];
    show(async (input, init) => {
      if (String(input).endsWith("preview"))
        return jsonResponse(previewResponse());
      if (init?.method === "POST") {
        attempts.push(init);
        if (attempts.length === 1) throw new Error("lost response");
        return jsonResponse(accepted, 202);
      }
      return jsonResponse(importResponse());
    });
    await selectAndReview();
    const button = screen.getByRole("button", { name: "Confirm import" });
    fireEvent.click(button);
    fireEvent.click(button);
    fireEvent.click(
      await screen.findByRole("button", { name: "Retry same upload" }),
    );
    await screen.findByText(/Upload complete/);
    expect(attempts).toHaveLength(2);
    expect(attempts[0].headers).toEqual(attempts[1].headers);
    const first = attempts[0].body as FormData,
      second = attempts[1].body as FormData;
    expect(first.get("preview_token")).toBe(second.get("preview_token"));
    expect(first.getAll("files")).toEqual(second.getAll("files"));
  });
  it.each([
    [409, "preview_changed"],
    [410, "preview_expired"],
  ])("requires fresh review after %s", async (status, code) => {
    let previews = 0;
    show(async (input) =>
      String(input).endsWith("preview")
        ? (previews++, jsonResponse(previewResponse()))
        : errorResponse(Number(status), String(code)),
    );
    await selectAndReview();
    fireEvent.click(screen.getByRole("button", { name: "Confirm import" }));
    fireEvent.click(
      await screen.findByRole("button", { name: "Review again" }),
    );
    await screen.findByRole("button", { name: "Confirm import" });
    expect(previews).toBe(2);
  });
  it("recovers an accepted import from server sources after return", async () => {
    const source = sourcesResponse();
    show(undefined, {
      ...source,
      leads: {
        ...source.leads,
        latest_import: {
          id: "import-one",
          status: "processing",
          submitted_at: "2026-10-10T20:00:00Z",
          completed_at: null,
          reason: null,
        },
      },
    });
    await screen.findByText(/Upload complete/);
    expect(
      screen.queryByRole("button", { name: "Confirm import" }),
    ).not.toBeInTheDocument();
  });
  it("stops status requests when leaving while the import remains durable", async () => {
    const deferred = deferredResponse();
    let signal: AbortSignal | undefined;
    const source = sourcesResponse();
    const { unmount } = show(
      (_input, init) => {
        signal = init?.signal as AbortSignal;
        return deferred.promise;
      },
      {
        ...source,
        leads: {
          ...source.leads,
          latest_import: {
            id: "import-one",
            status: "processing",
            submitted_at: "2026-10-10T20:00:00Z",
            completed_at: null,
            reason: null,
          },
        },
      },
    );
    await waitFor(() => expect(signal).toBeDefined());
    unmount();
    expect(signal?.aborted).toBe(true);
  });
  it("shows a terminal failure without removing previous uploads", async () => {
    const source = sourcesResponse();
    show(
      async () =>
        jsonResponse({
          ...importResponse("failed"),
          failure: {
            code: "source_changed",
            message: "Review the files again.",
          },
        }),
      {
        ...source,
        leads: {
          ...source.leads,
          last_successful_import_at: "2026-10-01T20:00:00Z",
          latest_import: {
            id: "import-one",
            status: "processing",
            submitted_at: "2026-10-10T20:00:00Z",
            completed_at: null,
            reason: null,
          },
        },
      },
    );
    await screen.findByText(/Your previous uploads are unchanged/);
    expect(
      screen.queryByText("Last uploaded: Not uploaded yet"),
    ).not.toBeInTheDocument();
  });
  it("uses remembered timezone without asking for it or currency", async () => {
    const { fetcher } = show(undefined, {
      ...sourcesResponse(),
      timezone: "America/Phoenix",
    });
    await selectAndReview();
    expect(
      screen.queryByLabelText("Ad account timezone"),
    ).not.toBeInTheDocument();
    const form = fetcher.mock.calls[0][1]?.body as FormData;
    expect(JSON.parse(String(form.get("metadata"))).timezone).toBe(
      "America/Phoenix",
    );
    expect(screen.queryByLabelText(/currency/i)).not.toBeInTheDocument();
  });
  it("allows the actual Adak timezone instead of substituting Anchorage", async () => {
    const { fetcher } = show();
    fireEvent.change(screen.getByLabelText("CSV files"), {
      target: { files: [new File(["csv"], "adak.csv")] },
    });
    fireEvent.change(screen.getByLabelText("Ad account timezone"), {
      target: { value: "America/Adak" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Review leads" }));
    await screen.findByRole("heading", { name: "Upload review" });
    const metadata = JSON.parse(
      String((fetcher.mock.calls[0][1]?.body as FormData).get("metadata")),
    );
    expect(metadata.timezone).toBe("America/Adak");
  });
  it("handles authentication failure through the existing session flow", async () => {
    const { auth } = show(async () => errorResponse(401, "unauthenticated"));
    fireEvent.change(screen.getByLabelText("CSV files"), {
      target: { files: [new File(["a"], "leads.csv")] },
    });
    fireEvent.click(screen.getByRole("button", { name: "Review leads" }));
    await waitFor(() => expect(auth).toHaveBeenCalledOnce());
  });
});
