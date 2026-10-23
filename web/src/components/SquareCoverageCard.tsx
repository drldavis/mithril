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
      <section
        className="rounded-2xl border border-line bg-[linear-gradient(115deg,var(--color-surface-raised),var(--color-surface-inset))] p-[clamp(1.25rem,4vw,2.4rem)] dashboard:px-6 dashboard:py-[clamp(0.85rem,1.8vh,1.6rem)] dashboard-compact:py-[0.65rem] dashboard-short:py-2"
        aria-labelledby="square-title"
      >
        <div className="mb-6 flex flex-wrap items-center justify-between gap-4 mobile:items-start dashboard:mb-2 dashboard-compact:mb-[0.35rem] [&_h2]:m-0 dashboard:[&_h2]:text-[clamp(1.15rem,2.4vh,1.6rem)] mobile:gap-3">
          <h2 id="square-title">
            <span
              className="mr-[0.7rem] inline-block align-middle text-[1.3em]"
              aria-hidden="true"
            >
              ▣
            </span>{" "}
            Square Payment Coverage
          </h2>
          <span className="rounded-[2rem] border border-positive-border bg-positive-surface px-[0.8rem] py-[0.35rem] text-[0.875rem] text-positive dashboard-short:py-[0.2rem]">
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
            <p className="mt-6 mb-0 text-[clamp(4.5rem,9vw,6.5rem)] leading-none font-[750] tracking-[-0.05em] dashboard:m-0 dashboard:text-[clamp(2.8rem,6.5vh,5rem)] dashboard-compact:text-[2.8rem]">
              —
            </p>
            <p className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-info-border bg-info-surface">
              Payment coverage is unavailable for these dates.{" "}
              <a href={connectionsHref} onClick={followAppLink}>
                Review connections
              </a>
              .
            </p>
          </>
        ) : (
          <>
            <p className="mt-6 mb-0 text-[clamp(4.5rem,9vw,6.5rem)] leading-none font-[750] tracking-[-0.05em] dashboard:m-0 dashboard:text-[clamp(2.8rem,6.5vh,5rem)] dashboard-compact:text-[2.8rem]">
              {formatPercent(coverage)}
            </p>
            <p className="mb-[0.6rem] text-[clamp(1.3rem,3vw,2rem)] font-[650] text-positive dashboard:mb-[0.4rem] dashboard:text-[clamp(1.15rem,2.6vh,1.6rem)] dashboard-compact:leading-[1.25]">
              of payment value sent to Meta
            </p>
            {coverage !== null ? (
              <>
                <div
                  className="h-[1.2rem] overflow-hidden rounded-lg bg-coverage-missing dashboard:h-[0.8rem]"
                  aria-hidden="true"
                >
                  <span
                    className="block h-full border-r-4 border-surface bg-accent"
                    style={{
                      width: `${Math.min(100, Math.max(0, coverage))}%`,
                    }}
                  />
                </div>
                <div className="mt-2 flex justify-between gap-4 font-[650] text-accent [&_span:last-child]:text-coverage-missing-text dashboard:mt-1 dashboard:text-[0.875rem]">
                  <span>{formatPercent(coverage)} sent</span>
                  <span>{formatPercent(100 - coverage)} not sent</span>
                </div>
              </>
            ) : (
              <p className="text-muted dashboard-compact:m-0 dashboard-compact:text-[0.8rem] dashboard-compact:leading-[1.4]">
                {square.completed_payment_value.amount_minor === 0
                  ? "No completed payments in this date range. Coverage is not yet available."
                  : "Coverage percentage is unavailable."}
              </p>
            )}
            <div className="mt-6 flex flex-wrap items-center gap-8 mobile:gap-4 dashboard:mt-2">
              <p className="m-0 grid min-w-[11rem] text-muted leading-[1.35]">
                <strong className="text-[1.9rem] text-foreground dashboard:text-[1.4rem] dashboard-short:text-[1.3rem]">
                  {formatMoney(square.sent_payment_value)}
                </strong>
                <span className="text-positive">
                  {square.sent_payment_value.currency} sent to Meta
                </span>
              </p>
              <p className="m-0 grid min-w-[11rem] text-muted leading-[1.35]">
                <strong className="text-[1.9rem] text-foreground dashboard:text-[1.4rem] dashboard-short:text-[1.3rem]">
                  {formatMoney(square.unmatched_payment_value)}
                </strong>
                <span>{square.unmatched_payment_value.currency} unmatched</span>
              </p>
              <a
                className="ml-auto rounded-xl border border-positive px-6 py-4 font-semibold text-foreground no-underline hover:text-link-hover mobile:ml-0 dashboard:px-4 dashboard:py-[0.65rem] [&_span]:pl-4"
                id="review-unmatched"
                href={review.href("unmatched")}
                onClick={(event) => review.onClick(event, "unmatched")}
              >
                Review {square.unmatched_payment_count} unmatched{" "}
                <span aria-hidden="true">›</span>
              </a>
            </div>
            <p className="mt-[1.6rem] mb-0 text-[0.875rem] text-muted wrap-anywhere dashboard:mt-2 dashboard:text-[0.8rem] dashboard:leading-[1.4] dashboard-compact:mt-[0.35rem]">
              Completed payment value:{" "}
              {formatMoney(square.completed_payment_value)}{" "}
              {square.completed_payment_value.currency} · Sent payments:{" "}
              {square.sent_payment_count}
            </p>
          </>
        )}
        <p className="mt-[1.6rem] mb-0 text-[0.875rem] text-muted wrap-anywhere dashboard:mt-2 dashboard:text-[0.8rem] dashboard:leading-[1.4] dashboard-compact:mt-[0.35rem]">
          {square.status === "stale" ? "Stale data · " : ""}Last synced:{" "}
          {formatTimestamp(square.last_synced_at, timezone)}
        </p>
      </section>
      {square.delivery_attention_count !== null &&
        square.delivery_attention_count > 0 && (
          <aside className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-warning-border bg-warning-surface dashboard:m-0 dashboard:flex dashboard:justify-between dashboard:gap-4 dashboard:px-4 dashboard:py-2 dashboard:[&_p]:m-0">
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
