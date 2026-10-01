import { Schema } from "effect";

export const UtcTimestamp = Schema.String.pipe(
  Schema.filter((value) => {
    const match =
      /^(\d{4}-\d{2}-\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d+)?(?:Z|\+00:00)$/.exec(
        value,
      );
    if (
      !match ||
      Number(match[2]) > 23 ||
      Number(match[3]) > 59 ||
      Number(match[4]) > 59
    )
      return false;
    const parsed = new Date(value);
    return (
      Number.isFinite(parsed.getTime()) &&
      parsed.toISOString().slice(0, 10) === match[1]
    );
  }),
);
export const Currency = Schema.String.pipe(Schema.pattern(/^[A-Z]{3}$/));
export const Timezone = Schema.String.pipe(
  Schema.filter((value) => {
    try {
      new Intl.DateTimeFormat("en", { timeZone: value });
      return true;
    } catch {
      return false;
    }
  }),
);
export const AdAccountSchema = Schema.Struct({
  id: Schema.String,
  name: Schema.String,
  currency: Currency,
  timezone: Timezone,
});
export const DatasetSchema = Schema.Struct({
  id: Schema.String,
  name: Schema.String,
});
const SyncStatus = Schema.Literal("not_started", "current", "stale", "failed");
const ProviderStatus = Schema.Literal(
  "disconnected",
  "connected",
  "needs_reauthorization",
);
export const ConnectionsSchema = Schema.Struct({
  square: Schema.Struct({
    status: ProviderStatus,
    merchant_name: Schema.NullOr(Schema.String),
    last_synced_at: Schema.NullOr(UtcTimestamp),
    sync_status: SyncStatus,
  }),
  meta: Schema.Struct({
    status: Schema.Union(
      ProviderStatus,
      Schema.Literal("selection_required", "delivery_authorization_required"),
    ),
    ad_account: Schema.NullOr(AdAccountSchema),
    dataset: Schema.NullOr(DatasetSchema),
    last_reported_at: Schema.NullOr(UtcTimestamp),
    reporting_status: SyncStatus,
  }),
  tracking: Schema.Union(
    Schema.Struct({
      status: Schema.Literal("inactive"),
      started_at: Schema.Null,
    }),
    Schema.Struct({
      status: Schema.Literal("active"),
      started_at: UtcTimestamp,
    }),
  ),
});
export const AssetsSchema = Schema.Struct({
  ad_accounts: Schema.Array(AdAccountSchema),
});
export const SelectionSchema = Schema.Struct({
  status: Schema.Literal("connected"),
  ad_account: AdAccountSchema,
  dataset: DatasetSchema,
});
export const AuthorizationSchema = Schema.Struct({
  authorization_url: Schema.String.pipe(
    Schema.filter((value) => {
      try {
        const url = new URL(value);
        return (
          url.username === "" &&
          url.password === "" &&
          (url.protocol === "https:" ||
            (url.protocol === "http:" &&
              ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname)))
        );
      } catch {
        return false;
      }
    }),
  ),
});
export type Connections = typeof ConnectionsSchema.Type;
export type MetaAssets = typeof AssetsSchema.Type;
export type MetaSelection = typeof SelectionSchema.Type;
export type Provider = "square" | "meta";
