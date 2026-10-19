import { Schema } from "effect";
import { Timezone, UtcTimestamp } from "./connectionSchemas";
import { isCalendarDate } from "../dates";
export const Count = Schema.Number.pipe(
  Schema.filter((n) => Number.isSafeInteger(n) && n >= 0),
);
export const CalendarDate = Schema.String.pipe(Schema.filter(isCalendarDate));
export const PeriodSchema = Schema.Struct({
  start_date: CalendarDate,
  end_date: CalendarDate,
}).pipe(Schema.filter((p) => p.start_date <= p.end_date));
export const ImportKindSchema = Schema.Literal("leads", "spend");
export type ImportKind = typeof ImportKindSchema.Type;
const ImportStatus = Schema.Literal(
  "queued",
  "processing",
  "succeeded",
  "failed",
);
export const SummarySchema = Schema.Struct({
  new_records: Schema.NullOr(Count),
  updated_records: Schema.NullOr(Count),
  unchanged_records: Schema.NullOr(Count),
  excluded_records: Schema.NullOr(Count),
  excluded_by_reason: Schema.Record({ key: Schema.String, value: Count }),
});
const DiagnosticSchema = Schema.Struct({
  code: Schema.String,
  message: Schema.String,
  row: Schema.NullOr(Count),
  column: Schema.NullOr(Schema.String),
});
export const FileReviewSchema = Schema.Struct({
  file_index: Count,
  filename: Schema.String,
  row_count: Count,
  start_date: Schema.NullOr(CalendarDate),
  end_date: Schema.NullOr(CalendarDate),
  period_source: Schema.NullOr(Schema.Literal("provided", "export")),
  errors: Schema.Array(DiagnosticSchema),
  warnings: Schema.Array(DiagnosticSchema),
});
export const PreviewSchema = Schema.Struct({
  ready: Schema.Boolean,
  preview_token: Schema.NullOr(Schema.String),
  expires_at: Schema.NullOr(UtcTimestamp),
  kind: ImportKindSchema,
  timezone: Schema.NullOr(Timezone),
  currency: Schema.Literal("USD"),
  required_fields: Schema.Array(Schema.String),
  files: Schema.Array(FileReviewSchema),
  summary: SummarySchema,
});
export type Preview = typeof PreviewSchema.Type;
export const AcceptedSchema = Schema.Struct({
  id: Schema.String,
  kind: ImportKindSchema,
  status: Schema.Literal("queued"),
  submitted_at: UtcTimestamp,
});
export type AcceptedImport = typeof AcceptedSchema.Type;
export const ImportSchema = Schema.Struct({
  id: Schema.String,
  kind: ImportKindSchema,
  status: ImportStatus,
  submitted_at: UtcTimestamp,
  completed_at: Schema.NullOr(UtcTimestamp),
  files: Schema.Array(FileReviewSchema),
  summary: SummarySchema,
  failure: Schema.NullOr(
    Schema.Struct({
      code: Schema.Literal("source_changed", "import_failed"),
      message: Schema.String,
    }),
  ),
});
export type ReportImport = typeof ImportSchema.Type;
const SourceSchema = Schema.Struct({
  latest_import: Schema.NullOr(
    Schema.Struct({
      id: Schema.String,
      status: ImportStatus,
      submitted_at: UtcTimestamp,
      completed_at: Schema.NullOr(UtcTimestamp),
      reason: Schema.NullOr(Schema.Literal("source_changed", "import_failed")),
    }),
  ),
  last_successful_import_at: Schema.NullOr(UtcTimestamp),
  uploaded_periods: Schema.Array(PeriodSchema),
});
export const SourcesSchema = Schema.Struct({
  timezone: Schema.NullOr(Timezone),
  currency: Schema.Literal("USD"),
  square: Schema.Struct({
    status: Schema.Literal(
      "not_started",
      "processing",
      "current",
      "stale",
      "failed",
    ),
    payments_checked_through: Schema.NullOr(UtcTimestamp),
    reason: Schema.NullOr(
      Schema.Literal(
        "square_connection_required",
        "square_reauthorization_required",
        "square_refresh_failed",
        "refresh_overdue",
      ),
    ),
  }),
  leads: SourceSchema,
  spend: SourceSchema,
});
export type ReportingSources = typeof SourcesSchema.Type;
