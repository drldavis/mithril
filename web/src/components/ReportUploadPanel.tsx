import { useEffect, useId, useRef, useState } from "react";
import type { ReportingApi } from "../api/ReportingApi";
import type {
  AcceptedImport,
  ImportKind,
  Preview,
  ReportImport,
  ReportingSources,
} from "../api/reportingSchemas";
import { useApiRequest, type ApiAccess } from "../hooks/useApiRequest";
import { formatTimestamp } from "../format";
import { followAppLink } from "../navigation";
import { ExportInstructions } from "./ExportInstructions";
import { RequestError } from "./RequestError";

interface SelectedFile {
  file: File;
  start: string;
  end: string;
}
export function ReportUploadPanel({
  kind,
  api,
  access,
  sources,
  onPublished,
}: {
  readonly kind: ImportKind;
  readonly api: ReportingApi;
  readonly access: ApiAccess;
  readonly sources: ReportingSources;
  readonly onPublished: () => void;
}) {
  const source = sources[kind];
  const errorId = useId();
  const errorFocus = useRef<HTMLDivElement>(null);
  const [files, setFiles] = useState<SelectedFile[]>([]);
  const [timezone, setTimezone] = useState("");
  const [importId, setImportId] = useState<string | null>(null);
  const [submissionKey, setSubmissionKey] = useState<string | null>(null);
  const [localError, setLocalError] = useState<string | null>(null);
  const review = useApiRequest<Preview>(access);
  const acceptance = useApiRequest<AcceptedImport>(access);
  const progress = useApiRequest<ReportImport>(access);
  const heading = useRef<HTMLHeadingElement>(null);
  const submitting = useRef(false);
  const notified = useRef<string | null>(null);
  const chooser = useRef<HTMLInputElement>(null);
  const { run: readImport } = progress;
  const latest = source.latest_import;
  const activeImportId =
    importId ??
    (latest && (latest.status === "queued" || latest.status === "processing")
      ? latest.id
      : null);
  const importFinished =
    progress.data?.id === activeImportId &&
    (progress.data.status === "succeeded" || progress.data.status === "failed");
  useEffect(() => {
    if (!activeImportId || importFinished) return;
    // Poll only accepted work; stopping this timer leaves durable server work intact.
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      await readImport(
        (token, signal) => api.get(activeImportId, token, signal),
        (value) => {
          if (value.status === "succeeded" || value.status === "failed") {
            if (notified.current !== value.id) {
              notified.current = value.id;
              onPublished();
            }
          }
        },
      );
      if (!cancelled) timer = setTimeout(() => void poll(), 2000);
    };
    void poll();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [activeImportId, importFinished, api, readImport, onPublished]);
  useEffect(() => {
    if (review.data || activeImportId) heading.current?.focus();
  }, [review.data, activeImportId]);
  useEffect(() => {
    if (localError || review.error || acceptance.error)
      errorFocus.current?.focus();
  }, [localError, review.error, acceptance.error]);
  const pending = !!activeImportId && !importFinished;
  const uploadPending = acceptance.status === "loading" || pending;
  const needsNewReview =
    acceptance.error &&
    ["PreviewChanged", "PreviewExpired", "IdempotencyConflict"].includes(
      acceptance.error._tag,
    );
  const acceptanceUncertain = acceptance.status === "error" && !needsNewReview;
  const clearReview = () => {
    review.reset();
    acceptance.reset();
    setSubmissionKey(null);
    setLocalError(null);
  };
  const cancel = () => {
    clearReview();
    setFiles([]);
    if (chooser.current) chooser.current.value = "";
  };
  const preview = () => {
    clearReview();
    setImportId(null);
    progress.reset();
    if (
      !files.length ||
      files.length > 10 ||
      files.reduce((n, f) => n + f.file.size, 0) > 25 * 1024 * 1024
    ) {
      setLocalError("Choose 1–10 CSV files, totaling no more than 25 MB.");
      return;
    }
    const zone = sources.timezone ?? timezone;
    void review.run((token, signal) =>
      api.preview(
        kind,
        files.map((f) => f.file),
        {
          ...(zone ? { timezone: zone } : {}),
          files: files.map((f, file_index) => ({
            file_index,
            start_date: f.start,
            end_date: f.end,
          })),
        },
        token,
        signal,
      ),
    );
  };
  const accept = () => {
    if (
      submitting.current ||
      !review.data?.ready ||
      !review.data.preview_token ||
      needsNewReview
    )
      return;
    submitting.current = true;
    const idempotencyKey = submissionKey ?? crypto.randomUUID();
    setSubmissionKey(idempotencyKey);
    const previewToken = review.data.preview_token;
    void acceptance
      .run(
        (token, signal) =>
          api.accept(
            files.map((f) => f.file),
            previewToken,
            idempotencyKey,
            token,
            signal,
          ),
        (value) => {
          setImportId(value.id);
          heading.current?.focus();
        },
      )
      .finally(() => {
        submitting.current = false;
      });
  };
  const updateFile = (index: number, field: "start" | "end", value: string) => {
    clearReview();
    setFiles((current) =>
      current.map((f, i) => (i === index ? { ...f, [field]: value } : f)),
    );
  };
  return (
    <section
      className="card upload-panel"
      aria-label={kind === "leads" ? "Lead uploads" : "Spend uploads"}
    >
      <h2>
        {kind === "leads"
          ? "Facebook & Instagram leads"
          : "Instant Form ad spend"}
      </h2>
      <p>
        Last uploaded:{" "}
        {source.last_successful_import_at
          ? formatTimestamp(source.last_successful_import_at)
          : "Not uploaded yet"}
      </p>
      {source.uploaded_periods.length > 0 && (
        <p>
          Uploaded periods:{" "}
          {source.uploaded_periods
            .map((p) => `${p.start_date} to ${p.end_date}`)
            .join("; ")}
        </p>
      )}
      <ExportInstructions kind={kind} />
      <fieldset
        disabled={
          uploadPending || acceptanceUncertain || review.status === "loading"
        }
      >
        <label>
          CSV files
          <input
            ref={chooser}
            aria-describedby={localError || review.error ? errorId : undefined}
            type="file"
            accept=".csv,.tsv,text/csv,text/tab-separated-values"
            multiple
            onChange={(event) => {
              clearReview();
              setFiles(
                Array.from(event.target.files ?? []).map((file) => ({
                  file,
                  start: "",
                  end: "",
                })),
              );
            }}
          />
        </label>
        {!sources.timezone ? (
          <label>
            Ad account timezone
            <select
              value={timezone}
              onChange={(event) => {
                clearReview();
                setTimezone(event.target.value);
              }}
            >
              <option value="">Choose your account timezone</option>
              {accountTimezones.map((zone) => (
                <option key={zone} value={zone}>
                  {zone.replaceAll("_", " ")}
                </option>
              ))}
            </select>
          </label>
        ) : (
          <p>Ad account timezone: {sources.timezone}</p>
        )}
        {files.map((file, index) => (
          <div className="upload-file" key={index}>
            <h3>{file.file.name}</h3>
            <div className="date-editor">
              <label>
                Export start date
                <input
                  type="date"
                  value={file.start}
                  onChange={(e) => updateFile(index, "start", e.target.value)}
                />
              </label>
              <label>
                Export end date
                <input
                  type="date"
                  value={file.end}
                  onChange={(e) => updateFile(index, "end", e.target.value)}
                />
              </label>
              <button
                type="button"
                className="quiet-button"
                onClick={() => {
                  clearReview();
                  setFiles((current) => current.filter((_, i) => i !== index));
                }}
              >
                Remove {file.file.name}
              </button>
            </div>
          </div>
        ))}
        <button type="button" disabled={!files.length} onClick={preview}>
          Review {kind === "leads" ? "leads" : "spend"}
        </button>
      </fieldset>
      <div ref={errorFocus} tabIndex={-1} id={errorId}>
        {localError && <p role="alert">{localError}</p>}
        <RequestError error={review.error} onRetry={preview} />
        <RequestError error={acceptance.error} />
      </div>
      {review.status === "loading" && <p role="status">Checking files…</p>}
      {(review.data || activeImportId) && (
        <h3 ref={heading} tabIndex={-1}>
          Upload review
        </h3>
      )}
      {review.data && !activeImportId && (
        <div>
          <UploadReviewDetails preview={review.data} kind={kind} />
          {review.data.ready && !needsNewReview && (
            <button type="button" disabled={uploadPending} onClick={accept}>
              {acceptance.status === "loading"
                ? "Submitting…"
                : acceptanceUncertain
                  ? "Retry same upload"
                  : "Confirm import"}
            </button>
          )}
          {needsNewReview && (
            <button type="button" onClick={preview}>
              Review again
            </button>
          )}
          {acceptanceUncertain && (
            <p>
              We could not confirm whether your upload was accepted. Retry the
              same upload to check safely without duplicating it. Keep this page
              open.
            </p>
          )}
        </div>
      )}
      {!uploadPending && !acceptanceUncertain && files.length > 0 && (
        <button type="button" className="quiet-button" onClick={cancel}>
          Cancel upload
        </button>
      )}
      <div aria-live="polite">
        {pending && (
          <p>
            Import accepted. Processing your files… You can leave this page and
            return to check progress.
          </p>
        )}
        {importFinished && progress.data?.status === "succeeded" && (
          <p>
            Upload complete.{" "}
            {kind === "leads"
              ? "Square matching may still be processing. Your last completed results stay available."
              : "Ad spend is ready for the uploaded dates."}{" "}
            <a href="/app" onClick={followAppLink}>
              View results
            </a>
          </p>
        )}
        {importFinished && progress.data?.failure && (
          <p role="alert">
            {progress.data.failure.message} Your previous uploads are unchanged.
            Review the files again to retry.
          </p>
        )}
        {!activeImportId && latest?.status === "failed" && (
          <p role="alert">
            The last upload failed. Previous successful uploads are unchanged.
            Select the files and review again.
          </p>
        )}
      </div>
      <RequestError error={progress.error} />
    </section>
  );
}

function UploadReviewDetails({
  preview,
  kind,
}: {
  readonly preview: Preview;
  readonly kind: ImportKind;
}) {
  return (
    <>
      {preview.files.map((file) => (
        <div key={file.file_index}>
          <h4>{file.filename}</h4>
          <p>
            {file.row_count} rows · {file.start_date ?? "Start date needed"} to{" "}
            {file.end_date ?? "End date needed"}
          </p>
          {[...file.errors, ...file.warnings].map((diagnostic, i) => (
            <p
              key={i}
              className={file.errors.includes(diagnostic) ? "error-text" : ""}
            >
              {diagnostic.row ? `Row ${diagnostic.row}: ` : ""}
              {diagnostic.message}
            </p>
          ))}
        </div>
      ))}
      {preview.required_fields.length > 0 && (
        <p role="alert">
          Complete the export dates and ad account timezone above, then review
          again.
        </p>
      )}
      <p>
        {preview.summary.new_records ?? "—"} new ·{" "}
        {preview.summary.updated_records ?? "—"} updated ·{" "}
        {preview.summary.unchanged_records ?? "—"} unchanged ·{" "}
        {preview.summary.excluded_records ?? "—"} excluded
      </p>
      <p>
        These dates describe the files you selected, not every lead or ad in
        your account. Include all intended{" "}
        {kind === "leads" ? "forms" : "Instant Form ads"} before importing.
      </p>
    </>
  );
}

// Keep common US choices first, followed by every canonical IANA timezone.
const commonTimezones = [
  "America/New_York",
  "America/Chicago",
  "America/Denver",
  "America/Phoenix",
  "America/Los_Angeles",
  "America/Anchorage",
  "America/Adak",
  "Pacific/Honolulu",
  "UTC",
];
const accountTimezones = [
  ...new Set([...commonTimezones, ...Intl.supportedValuesOf("timeZone")]),
];
