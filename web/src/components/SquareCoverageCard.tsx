import type { Dashboard } from "../api/dashboardSchemas";
import type { IssueCategory } from "../api/paymentIssueSchemas";
import { formatMoney, formatPercent, formatTimestamp } from "../format";
import { followAppLink } from "../navigation";
import type { MouseEvent } from "react";
export interface ReviewLink {
  readonly href: (category: IssueCategory) => string;
  readonly onClick: (
    event: MouseEvent<HTMLAnchorElement>,
    category: IssueCategory,
  ) => void;
}
export function SquareCoverageCard({
  square,
  timezone,
  connectionsHref,
  review,
}: {
  readonly square: Dashboard["square"];
  readonly timezone: string;
  readonly connectionsHref: string;
  readonly review: ReviewLink;
}) {
  const coverage = square.coverage_percent;
  return (
    <>
      <section className="card metric-card" aria-labelledby="square-title">
        <div className="card-heading">
          <h2 id="square-title">
            <span className="provider-symbol" aria-hidden="true">
              ▣
            </span>{" "}
            Square Payment Coverage
          </h2>
          <span className="status-badge">
            {
              {
                current: "Current sync",
                stale: "Stale sync",
                unavailable: "Unavailable",
              }[square.status]
            }
          </span>
        </div>
        {square.status === "unavailable" ? (
          <>
            <p className="coverage-number">—</p>
            <p className="notice">
              Payment coverage is unavailable for these dates.{" "}
              <a href={connectionsHref} onClick={followAppLink}>
                Review connections
              </a>
              .
            </p>
          </>
        ) : (
          <>
            <p className="coverage-number">{formatPercent(coverage)}</p>
            <p className="coverage-caption">of payment value sent to Meta</p>
            {coverage !== null ? (
              <>
                <div className="coverage-bar" aria-hidden="true">
                  <span
                    style={{
                      width: `${Math.min(100, Math.max(0, coverage))}%`,
                    }}
                  />
                </div>
                <div className="coverage-labels">
                  <span>{formatPercent(coverage)} sent</span>
                  <span>{formatPercent(100 - coverage)} not sent</span>
                </div>
              </>
            ) : (
              <p className="muted">
                {square.completed_payment_value.amount_minor === 0
                  ? "No completed payments in this date range. Coverage is not yet available."
                  : "Coverage percentage is unavailable."}
              </p>
            )}
            <div className="coverage-values">
              <p>
                <strong>{formatMoney(square.sent_payment_value)}</strong>
                <span className="supporting">
                  {square.sent_payment_value.currency} sent to Meta
                </span>
              </p>
              <p>
                <strong>{formatMoney(square.unmatched_payment_value)}</strong>
                <span>{square.unmatched_payment_value.currency} unmatched</span>
              </p>
              <a
                className="review-link"
                id="review-unmatched"
                href={review.href("unmatched")}
                onClick={(event) => review.onClick(event, "unmatched")}
              >
                Review {square.unmatched_payment_count} unmatched{" "}
                <span aria-hidden="true">›</span>
              </a>
            </div>
            <p className="metric-context">
              Completed payment value:{" "}
              {formatMoney(square.completed_payment_value)}{" "}
              {square.completed_payment_value.currency} · Sent payments:{" "}
              {square.sent_payment_count}
            </p>
          </>
        )}
        <p className="metric-context">
          {square.status === "stale" ? "Stale data · " : ""}Last synced:{" "}
          {formatTimestamp(square.last_synced_at, timezone)}
          <br />
          Square dates use payment completion time in {timezone}. Accepted
          events are not necessarily attributed by Meta.
        </p>
      </section>
      {square.delivery_attention_count !== null &&
        square.delivery_attention_count > 0 && (
          <aside className="notice attention-notice">
            <p>
              {square.delivery_attention_count} payments need delivery
              attention.
            </p>
            <a
              id="review-delivery_attention"
              href={review.href("delivery_attention")}
              onClick={(event) => review.onClick(event, "delivery_attention")}
            >
              Review delivery attention
            </a>
          </aside>
        )}
    </>
  );
}
