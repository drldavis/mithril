import { useCallback, useEffect, useRef, useState } from "react";
import type { PaymentIssuesApi } from "../api/PaymentIssuesApi";
import type { DashboardApi } from "../api/DashboardApi";
import type { Dashboard } from "../api/dashboardSchemas";
import type {
  IssueCategory,
  PaymentIssue,
  PaymentIssues,
} from "../api/paymentIssueSchemas";
import { useApiRequest, type ApiAccess } from "../hooks/useApiRequest";
import { rangeQuery, type DateRange } from "../dates";
import { formatMoney, formatTimestamp } from "../format";
import { followAppLink } from "../navigation";
import { RequestError } from "../components/RequestError";
const reasons: Record<PaymentIssue["reason"], string> = {
  customer_not_linked: "No linked customer",
  no_usable_customer_identifier: "No usable email or phone",
  delivery_failed: "Delivery failed",
  delivery_outcome_unknown: "Delivery outcome unknown",
};
export function PaymentIssuesPage({
  api,
  dashboardApi,
  access,
  range,
  category,
}: {
  readonly api: PaymentIssuesApi;
  readonly dashboardApi: DashboardApi;
  readonly access: ApiAccess;
  readonly range: DateRange;
  readonly category: IssueCategory;
}) {
  const [rows, setRows] = useState<readonly PaymentIssue[]>([]);
  const requestedCursor = useRef<string | null>(null);
  const request = useApiRequest<PaymentIssues>(access);
  const context = useApiRequest<Dashboard>(access);
  const { run } = request;
  const { run: loadContext } = context;
  const { start_date, end_date } = range;
  const carriedTimezone =
    window.history.state?.range === rangeQuery(range) &&
    typeof window.history.state?.reportingTimezone === "string"
      ? (window.history.state.reportingTimezone as string)
      : null;
  const load = useCallback(
    (cursor: string | null) => {
      requestedCursor.current = cursor;
      void run(
        (token, signal) =>
          api.get({ start_date, end_date }, category, cursor, token, signal),
        (page) =>
          setRows((previous) => {
            const merged = new Map(previous.map((row) => [row.id, row]));
            for (const row of page.issues) merged.set(row.id, row);
            return [...merged.values()];
          }),
      );
    },
    [api, run, start_date, end_date, category],
  );
  useEffect(() => {
    load(null);
  }, [load]);
  const readContext = useCallback(
    () =>
      void loadContext((token, signal) =>
        dashboardApi.get({ start_date, end_date }, token, signal),
      ),
    [dashboardApi, loadContext, start_date, end_date],
  );
  useEffect(() => {
    if (!carriedTimezone) readContext();
  }, [carriedTimezone, readContext]);
  const timezone = carriedTimezone ?? context.data?.date_range.timezone;
  const contextPending =
    !timezone && (context.status === "idle" || context.status === "loading");
  const busy = request.status === "idle" || request.status === "loading";
  const nextCursor = request.data?.next_cursor ?? null;
  const canLoadMore = !busy && request.error === null && nextCursor !== null;
  return (
    <>
      <a
        className="mb-[1.2rem] inline-block"
        href={`/app?${rangeQuery(range)}`}
        onClick={(event) =>
          followAppLink(event, { returnFocus: `review-${category}` })
        }
      >
        ← Back to dashboard
      </a>
      {contextPending ? (
        <p role="status">Loading reporting timezone…</p>
      ) : (
        <p className="mt-0 mb-[0.4rem] text-[0.875rem] text-muted dashboard:m-0 dashboard-compact:leading-[1.2]">
          Payment completion time ·{" "}
          {timezone ?? "UTC (reporting timezone unavailable)"}
        </p>
      )}
      {context.error && (
        <p className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-info-border bg-info-surface">
          Reporting context could not be loaded. Dates below are labeled UTC.{" "}
          <button
            className="border-line bg-transparent text-quiet [&:hover:not(:disabled):not([aria-disabled=true])]:bg-surface-hover"
            onClick={readContext}
          >
            Retry reporting context
          </button>
        </p>
      )}
      <RequestError
        error={request.error}
        onRetry={() => load(requestedCursor.current)}
        retryLabel={rows.length ? "Retry loading more" : "Retry payments"}
      />
      {busy && (
        <p role="status">
          {rows.length ? "Loading more payments…" : "Loading payments…"}
        </p>
      )}
      {!busy && !request.error && rows.length === 0 && (
        <p className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-info-border bg-info-surface">
          {category === "unmatched"
            ? "No unmatched payments"
            : "No payments need delivery attention"}{" "}
          in this date range.
        </p>
      )}
      {!contextPending && rows.length > 0 && (
        <div className="rounded-2xl border border-line bg-[linear-gradient(115deg,var(--color-surface-raised),var(--color-surface-inset))] p-[clamp(1.25rem,4vw,2.4rem)] mt-4 mobile:p-4">
          <table className="w-full border-collapse text-left mobile:block">
            <caption className="sr-only">
              {category === "unmatched"
                ? "Unmatched payments"
                : "Payments needing delivery attention"}
            </caption>
            <thead className="mobile:sr-only">
              <tr className="mobile:block mobile:w-full mobile:border-b mobile:border-line mobile:py-2 mobile:last:border-0 [&:last-child_td]:border-b-0">
                <th
                  className="border-b border-line px-3 py-4 font-medium text-muted wrap-anywhere"
                  scope="col"
                >
                  Completed
                </th>
                <th
                  className="border-b border-line px-3 py-4 font-medium text-muted wrap-anywhere"
                  scope="col"
                >
                  Amount
                </th>
                <th
                  className="border-b border-line px-3 py-4 font-medium text-muted wrap-anywhere"
                  scope="col"
                >
                  Reason
                </th>
              </tr>
            </thead>
            <tbody className="mobile:block mobile:w-full">
              {rows.map((row) => (
                <tr
                  className="mobile:block mobile:w-full mobile:border-b mobile:border-line mobile:py-2 mobile:last:border-0 [&:last-child_td]:border-b-0"
                  key={row.id}
                >
                  <td
                    className="border-b border-line px-3 py-4 wrap-anywhere mobile:block mobile:w-full mobile:border-0 mobile:px-0 mobile:py-2 mobile:before:mb-1 mobile:before:block mobile:before:text-[0.875rem] mobile:before:text-muted mobile:before:content-[attr(data-label)]"
                    data-label="Completed"
                  >
                    {formatTimestamp(row.completed_at, timezone ?? "UTC")}
                  </td>
                  <td
                    className="border-b border-line px-3 py-4 wrap-anywhere mobile:block mobile:w-full mobile:border-0 mobile:px-0 mobile:py-2 mobile:before:mb-1 mobile:before:block mobile:before:text-[0.875rem] mobile:before:text-muted mobile:before:content-[attr(data-label)]"
                    data-label="Amount"
                  >
                    {formatMoney(row.amount)} {row.amount.currency}
                  </td>
                  <td
                    className="border-b border-line px-3 py-4 wrap-anywhere mobile:block mobile:w-full mobile:border-0 mobile:px-0 mobile:py-2 mobile:before:mb-1 mobile:before:block mobile:before:text-[0.875rem] mobile:before:text-muted mobile:before:content-[attr(data-label)]"
                    data-label="Reason"
                  >
                    {reasons[row.reason]}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {rows.length > 0 && (
        <div className="mt-6 flex items-center justify-between gap-4 [&_p]:m-0">
          <p role="status">{rows.length} payments shown</p>
          <button
            type="button"
            aria-disabled={!canLoadMore}
            onClick={() => {
              if (canLoadMore) load(nextCursor);
            }}
          >
            {request.data?.next_cursor === null
              ? "All payments loaded"
              : "Load more"}
          </button>
        </div>
      )}
    </>
  );
}
