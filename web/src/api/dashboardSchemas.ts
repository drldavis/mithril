import { Schema } from "effect";
import { Currency, Timezone, UtcTimestamp } from "./connectionSchemas";
import { isCalendarDate } from "../dates";

const SafeInteger = Schema.Number.pipe(Schema.filter(Number.isSafeInteger));
const FiniteNumber = Schema.Number.pipe(Schema.filter(Number.isFinite));
export const MoneySchema = Schema.Struct({
  amount_minor: SafeInteger,
  currency: Currency,
});
const CalendarDate = Schema.String.pipe(Schema.filter(isCalendarDate));
const availableStatus = Schema.Literal("current", "stale");
const metaContext = {
  attribution_setting: Schema.String,
  reporting_date_basis: Schema.String,
};
export const DashboardSchema = Schema.Struct({
  date_range: Schema.Struct({
    start_date: CalendarDate,
    end_date: CalendarDate,
    timezone: Timezone,
  }).pipe(Schema.filter((range) => range.start_date <= range.end_date)),
  meta: Schema.Union(
    Schema.Struct({
      status: availableStatus,
      spend: MoneySchema,
      attributed_revenue: MoneySchema,
      roas: Schema.NullOr(FiniteNumber),
      last_refreshed_at: Schema.NullOr(UtcTimestamp),
      ...metaContext,
    }),
    Schema.Struct({
      status: Schema.Literal("unavailable"),
      spend: Schema.Null,
      attributed_revenue: Schema.Null,
      roas: Schema.Null,
      last_refreshed_at: Schema.Null,
      ...metaContext,
    }),
  ),
  square: Schema.Union(
    Schema.Struct({
      status: availableStatus,
      completed_payment_value: MoneySchema,
      sent_payment_value: MoneySchema,
      coverage_percent: Schema.NullOr(FiniteNumber),
      sent_payment_count: SafeInteger,
      unmatched_payment_count: SafeInteger,
      unmatched_payment_value: MoneySchema,
      delivery_attention_count: SafeInteger,
      last_synced_at: Schema.NullOr(UtcTimestamp),
    }),
    Schema.Struct({
      status: Schema.Literal("unavailable"),
      completed_payment_value: Schema.Null,
      sent_payment_value: Schema.Null,
      coverage_percent: Schema.Null,
      sent_payment_count: Schema.Null,
      unmatched_payment_count: Schema.Null,
      unmatched_payment_value: Schema.Null,
      delivery_attention_count: Schema.Null,
      last_synced_at: Schema.Null,
    }),
  ),
});
export type Dashboard = typeof DashboardSchema.Type;
