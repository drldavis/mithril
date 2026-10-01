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
    <section className="card metric-card" aria-labelledby="meta-title">
      <div className="card-heading">
        <h2 id="meta-title">
          <span className="provider-symbol meta-symbol" aria-hidden="true">
            ∞
          </span>{" "}
          Meta Ad Performance
        </h2>
        <span className="status-badge">
          {
            {
              current: "Current reporting",
              stale: "Stale reporting",
              unavailable: "Unavailable",
            }[meta.status]
          }
        </span>
      </div>
      <p className="roas-headline">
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
          <div className="money-comparison">
            <div className="comparison-row">
              <p>
                <strong>{formatMoney(meta.spend)}</strong>{" "}
                <span>{meta.spend.currency} ad spend</span>
              </p>
              {comparable && (
                <div className="chart-track" aria-hidden="true">
                  <span
                    className="spend-bar"
                    style={{
                      width: `${scale ? (Math.max(0, meta.spend.amount_minor) / scale) * 100 : 0}%`,
                    }}
                  />
                </div>
              )}
            </div>
            <div className="comparison-row">
              <p>
                <strong>{formatMoney(meta.attributed_revenue)}</strong>{" "}
                <span className="supporting">
                  {meta.attributed_revenue.currency} attributed revenue
                </span>
              </p>
              {comparable && (
                <div className="chart-track" aria-hidden="true">
                  <span
                    style={{
                      width: `${scale ? (Math.max(0, meta.attributed_revenue.amount_minor) / scale) * 100 : 0}%`,
                    }}
                  />
                </div>
              )}
            </div>
          </div>
          {!comparable && (
            <p className="notice">
              Spend and revenue use different currencies; a monetary comparison
              is unavailable.
            </p>
          )}
          {meta.spend.amount_minor === 0 && (
            <p className="muted">
              Return on ad spend cannot be calculated with zero spend.
            </p>
          )}
        </>
      ) : (
        <p className="notice">
          Metrics: —. Reporting is not available for these dates.{" "}
          <a href={connectionsHref} onClick={followAppLink}>
            Review connections
          </a>
          .
        </p>
      )}
      <p className="metric-context">
        {meta.status === "stale" ? "Stale data · " : ""}Last refreshed:{" "}
        {formatTimestamp(meta.last_refreshed_at, timezone)}
        <br />
        Attribution: {meta.attribution_setting} · Reporting date basis:{" "}
        {meta.reporting_date_basis} · Timezone: {timezone}
      </p>
    </section>
  );
}
