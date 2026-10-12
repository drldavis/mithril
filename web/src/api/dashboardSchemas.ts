import { Schema } from "effect";
import { Currency, Timezone, UtcTimestamp } from "./connectionSchemas";
import { CalendarDate, Count, PeriodSchema } from "./reportingSchemas";
export const MoneySchema = Schema.Struct({
  amount_minor: Schema.Number.pipe(Schema.filter(Number.isSafeInteger)),
  currency: Currency,
});
const UsdMoney = Schema.Struct({
  amount_minor: Count,
  currency: Schema.Literal("USD"),
});
const Reason = Schema.NullOr(
  Schema.Literal(
    "not_uploaded",
    "timezone_required",
    "outside_uploaded_periods",
    "processing",
    "square_connection_required",
    "square_reauthorization_required",
    "square_refresh_failed",
    "refresh_overdue",
    "mixed_currency",
  ),
);
const Status = Schema.Literal("current", "stale");
const Amount = Schema.Union(
  Schema.Struct({ status: Status, reason: Reason, money: UsdMoney }),
  Schema.Struct({
    status: Schema.Literal("unavailable"),
    reason: Reason,
    money: Schema.Null,
  }),
);
const reasons = Schema.Record({ key: Schema.String, value: Count });
const Leads = Schema.Union(
  Schema.Struct({
    status: Status,
    reason: Reason,
    verified_count: Count,
    converted_count: Count,
    conversion_rate: Schema.NullOr(
      Schema.Number.pipe(
        Schema.filter((n) => Number.isFinite(n) && n >= 0 && n <= 1),
      ),
    ),
    unverified_submission_count: Count,
    unverified_reasons: reasons,
  }),
  Schema.Struct({
    status: Schema.Literal("unavailable"),
    reason: Reason,
    verified_count: Schema.Null,
    converted_count: Schema.Null,
    conversion_rate: Schema.Null,
    unverified_submission_count: Schema.Null,
    unverified_reasons: reasons,
  }),
);
export const DashboardSchema = Schema.Struct({
  label: Schema.Literal("Results for uploaded leads"),
  date_range: Schema.Struct({
    start_date: Schema.NullOr(CalendarDate),
    end_date: Schema.NullOr(CalendarDate),
    timezone: Schema.NullOr(Timezone),
  }).pipe(
    Schema.filter((range) =>
      range.start_date === null
        ? range.end_date === null
        : range.end_date !== null && range.start_date <= range.end_date,
    ),
  ),
  actual_date_range: Schema.NullOr(PeriodSchema),
  lead_uploaded_periods: Schema.Array(PeriodSchema),
  spend_uploaded_periods: Schema.Array(PeriodSchema),
  payments_checked_through: Schema.NullOr(UtcTimestamp),
  results_updated_at: Schema.NullOr(UtcTimestamp),
  leads: Leads,
  spend: Amount,
  revenue: Amount,
  notes: Schema.Array(Schema.String),
});
export type Dashboard = typeof DashboardSchema.Type;
