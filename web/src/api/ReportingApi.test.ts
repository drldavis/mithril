import { Effect, Either } from "effect";
import { describe, expect, it, vi } from "vitest";
import { makeReportingApi } from "./ReportingApi";
import { errorResponse, jsonResponse, previewResponse } from "../test/http";
import type { Fetch } from "./http";
describe("Reporting uploads HTTP", () => {
  it("sends ordered original files with browser-generated multipart boundary", async () => {
    const files = [new File(["one"], "one.csv"), new File(["two"], "two.csv")];
    const fetcher = vi.fn<Fetch>(async () => jsonResponse(previewResponse()));
    const metadata = {
      timezone: "America/Denver",
      files: [
        { file_index: 0, start_date: "2026-09-01", end_date: "2026-09-30" },
      ],
    };
    await Effect.runPromise(
      makeReportingApi(fetcher).preview("leads", files, metadata, "token"),
    );
    const init = fetcher.mock.calls[0][1]!;
    expect(init.headers).toEqual({ Authorization: "Bearer token" });
    const form = init.body as FormData;
    expect(form.getAll("files")).toEqual(files);
    expect(form.get("metadata")).toBe(JSON.stringify(metadata));
  });
  it("accepts 202 and preserves the provided idempotency key", async () => {
    const fetcher = vi.fn<Fetch>(async () =>
      jsonResponse(
        {
          id: "one",
          kind: "leads",
          status: "queued",
          submitted_at: "2026-10-10T20:00:00Z",
        },
        202,
      ),
    );
    await Effect.runPromise(
      makeReportingApi(fetcher).accept(
        [new File(["csv"], "a.csv")],
        "sealed",
        "key",
        "token",
      ),
    );
    expect(fetcher.mock.calls[0][1]?.headers).toEqual({
      Authorization: "Bearer token",
      "Idempotency-Key": "key",
    });
  });
  it.each([
    [409, "preview_changed", "PreviewChanged"],
    [410, "preview_expired", "PreviewExpired"],
    [409, "idempotency_conflict", "IdempotencyConflict"],
    [413, "upload_too_large", "UploadTooLarge"],
    [415, "unsupported_media_type", "UnsupportedMediaType"],
  ])("maps %s %s", async (status, code, tag) => {
    const result = await Effect.runPromise(
      Effect.either(
        makeReportingApi(async () =>
          errorResponse(Number(status), String(code)),
        ).accept([], "p", "k", "t"),
      ),
    );
    expect(Either.isLeft(result) && result.left._tag).toBe(tag);
  });
});
