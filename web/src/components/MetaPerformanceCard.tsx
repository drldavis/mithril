import type { Dashboard } from "../api/dashboardSchemas";
import { formatMoney, formatRatio, formatTimestamp } from "../format";
import { followAppLink } from "../navigation";
export function MetaPerformanceCard({
  meta,
  timezone,
  connectionsHref,
}: {
  readonly meta: Dashboard["meta"];
  readonly timezone: string;
  readonly connectionsHref: string;
}) {
  const available = meta.status !== "unavailable";
  const comparable =
    available && meta.spend.currency === meta.attributed_revenue.currency;
  const scale = available
    ? Math.max(meta.spend.amount_minor, meta.attributed_revenue.amount_minor, 0)
    : 0;
  const ratioAvailable =
    available &&
    meta.spend.amount_minor !== 0 &&
    meta.roas !== null &&
    comparable;
  let headline = "Meta reporting is unavailable";
  if (available)
    headline =
      meta.spend.amount_minor === 0
        ? "No ad spend in this date range"
        : "Return on ad spend is unavailable";
  return (
    <section
      className="rounded-2xl border border-line bg-[linear-gradient(115deg,var(--color-surface-raised),var(--color-surface-inset))] p-[clamp(1.25rem,4vw,2.4rem)] dashboard:px-6 dashboard:py-[clamp(0.85rem,1.8vh,1.6rem)] dashboard-compact:py-[0.65rem] dashboard-short:py-2"
      aria-labelledby="meta-title"
    >
      <div className="mb-6 flex flex-wrap items-center justify-between gap-4 mobile:items-start dashboard:mb-2 dashboard-compact:mb-[0.35rem] [&_h2]:m-0 dashboard:[&_h2]:text-[clamp(1.15rem,2.4vh,1.6rem)] mobile:gap-3">
        <h2 id="meta-title">
          <span
            className="mr-[0.7rem] inline-block align-middle text-[1.3em] text-accent"
            aria-hidden="true"
          >
            ∞
          </span>{" "}
          Meta Ad Performance
        </h2>
        <span className="rounded-[2rem] border border-positive-border bg-positive-surface px-[0.8rem] py-[0.35rem] text-[0.875rem] text-positive dashboard-short:py-[0.2rem]">
          {
            {
              current: "Current reporting",
              stale: "Stale reporting",
              unavailable: "Unavailable",
            }[meta.status]
          }
        </span>
      </div>
      <p className="mt-[1.6rem] mb-[2.6rem] max-w-[60rem] text-[clamp(1.8rem,4.3vw,3.7rem)] leading-[1.14] font-[750] tracking-[-0.035em] [&_strong]:text-accent dashboard:mt-2 dashboard:mb-3 dashboard:max-w-none dashboard:text-[clamp(1.6rem,3.7vh,2.8rem)] dashboard-compact:mt-[0.35rem] dashboard-compact:mb-2 dashboard-compact:text-[1.6rem]">
        {ratioAvailable ? (
          <>
            Meta attributed{" "}
            <strong>
              {formatRatio(meta.roas, meta.attributed_revenue.currency)}
            </strong>{" "}
            in revenue per {formatRatio(1, meta.spend.currency)} spent
          </>
        ) : (
          headline
        )}
      </p>
      {available ? (
        <>
          <div className="grid gap-[1.3rem] dashboard:gap-[0.4rem]">
            <div className="grid grid-cols-[minmax(17rem,1fr)_2fr] items-center gap-6 tablet:grid-cols-1 tablet:gap-[0.6rem] dashboard:grid-cols-[minmax(20rem,1fr)_2fr]">
              <p className="m-0 text-[1.15rem] text-muted dashboard:text-[1rem] dashboard-compact:leading-[1.25]">
                <strong className="mr-[0.3rem] text-[1.65rem] text-foreground dashboard:text-[1.4rem] dashboard-short:text-[1.3rem]">
                  {formatMoney(meta.spend)}
                </strong>{" "}
                <span>{meta.spend.currency} ad spend</span>
              </p>
              {comparable && (
                <div
                  className="h-6 overflow-hidden rounded-lg bg-chart-track dashboard:h-4"
                  aria-hidden="true"
                >
                  <span
                    className="block h-full rounded-lg bg-chart-spend"
                    style={{
                      width: `${scale ? (Math.max(0, meta.spend.amount_minor) / scale) * 100 : 0}%`,
                    }}
                  />
                </div>
              )}
            </div>
            <div className="grid grid-cols-[minmax(17rem,1fr)_2fr] items-center gap-6 tablet:grid-cols-1 tablet:gap-[0.6rem] dashboard:grid-cols-[minmax(20rem,1fr)_2fr]">
              <p className="m-0 text-[1.15rem] text-muted dashboard:text-[1rem] dashboard-compact:leading-[1.25]">
                <strong className="mr-[0.3rem] text-[1.65rem] text-foreground dashboard:text-[1.4rem] dashboard-short:text-[1.3rem]">
                  {formatMoney(meta.attributed_revenue)}
                </strong>{" "}
                <span className="text-positive">
                  {meta.attributed_revenue.currency} attributed revenue
                </span>
              </p>
              {comparable && (
                <div
                  className="h-6 overflow-hidden rounded-lg bg-chart-track dashboard:h-4"
                  aria-hidden="true"
                >
                  <span
                    className="block h-full rounded-lg bg-accent"
                    style={{
                      width: `${scale ? (Math.max(0, meta.attributed_revenue.amount_minor) / scale) * 100 : 0}%`,
                    }}
                  />
                </div>
              )}
            </div>
          </div>
          {!comparable && (
            <p className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-info-border bg-info-surface">
              Spend and revenue use different currencies; a monetary comparison
              is unavailable.
            </p>
          )}
          {meta.spend.amount_minor === 0 && (
            <p className="text-muted dashboard-compact:m-0 dashboard-compact:text-[0.8rem] dashboard-compact:leading-[1.4]">
              Return on ad spend cannot be calculated with zero spend.
            </p>
          )}
        </>
      ) : (
        <p className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-info-border bg-info-surface">
          Metrics: —. Reporting is not available for these dates.{" "}
          <a href={connectionsHref} onClick={followAppLink}>
            Review connections
          </a>
          .
        </p>
      )}
      <p className="mt-[1.6rem] mb-0 text-[0.875rem] text-muted wrap-anywhere dashboard:mt-2 dashboard:text-[0.8rem] dashboard:leading-[1.4] dashboard-compact:mt-[0.35rem]">
        {meta.status === "stale" ? "Stale data · " : ""}Last refreshed:{" "}
        {formatTimestamp(meta.last_refreshed_at, timezone)}
      </p>
    </section>
  );
}
