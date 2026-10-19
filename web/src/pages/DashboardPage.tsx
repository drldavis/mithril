import { useCallback, useEffect } from "react";
import type { DashboardApi } from "../api/DashboardApi";
import type { Dashboard } from "../api/dashboardSchemas";
import { useApiRequest, type ApiAccess } from "../hooks/useApiRequest";
import { rangeQuery, type DateRange } from "../dates";
import { RequestError } from "../components/RequestError";
import { DateRangeControl } from "../components/DateRangeControl";
import { followAppLink, navigate } from "../navigation";
import { formatMoney, formatPercent, formatTimestamp } from "../format";
const explanations: Record<string, string> = {
  not_uploaded: "Not uploaded yet.",
  timezone_required: "Choose the ad account timezone when uploading.",
  outside_uploaded_periods:
    "The selected dates are not fully covered by your uploads.",
  processing: "Updating results. Last completed results remain visible.",
  square_connection_required:
    "Connect Square on the Data page to match payments.",
  square_reauthorization_required:
    "Reconnect Square on the Data page to resume matching.",
  square_refresh_failed:
    "Payment refresh failed. Showing the last completed results when available.",
  refresh_overdue: "Payment results need to refresh.",
  mixed_currency:
    "Matched payments contain different currencies, so revenue cannot be compared.",
};
function Availability({
  status,
  reason,
}: {
  readonly status: string;
  readonly reason: string | null;
}) {
  return (
    <p className={status === "stale" ? "notice" : "muted"}>
      {status === "stale" ? "Stale · " : ""}
      {reason
        ? explanations[reason]
        : status === "unavailable"
          ? "Not available yet."
          : ""}
    </p>
  );
}
export function DashboardPage({
  api,
  access,
  range,
  invalid = false,
}: {
  readonly api: DashboardApi;
  readonly access: ApiAccess;
  readonly range: DateRange | null;
  readonly invalid?: boolean;
}) {
  const { run, status, data, error } = useApiRequest<Dashboard>(access);
  const start = range?.start_date,
    end = range?.end_date;
  const load = useCallback(() => {
    if (!invalid)
      void run((token, signal) =>
        api.get(
          start && end ? { start_date: start, end_date: end } : null,
          token,
          signal,
        ),
      );
  }, [api, run, start, end, invalid]);
  useEffect(load, [load]);
  const processing =
    data?.leads.reason === "processing" ||
    data?.revenue.reason === "processing";
  useEffect(() => {
    if (!processing || status === "loading") return;
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  }, [processing, status, load]);
  const selected =
    range ??
    (data?.date_range.start_date && data.date_range.end_date
      ? {
          start_date: data.date_range.start_date,
          end_date: data.date_range.end_date,
        }
      : null);
  return (
    <>
      <p>Results for uploaded leads</p>
      <DateRangeControl
        key={selected ? `${selected.start_date}/${selected.end_date}` : "unset"}
        range={selected}
        onApply={(next) => navigate(`/app?${rangeQuery(next)}`)}
      />
      <p>
        <a href="/app" onClick={followAppLink}>
          Last three completed months
        </a>{" "}
        ·{" "}
        <a
          href={`/data${range ? `?${rangeQuery(range)}` : ""}`}
          onClick={followAppLink}
        >
          Manage data
        </a>
      </p>
      {invalid && (
        <p role="alert">
          The URL contains invalid dates. Choose a valid range above.
        </p>
      )}
      <RequestError error={error} onRetry={load} />
      {status === "loading" && !data && <p role="status">Loading results…</p>}
      {data && (
        <>
          <p>
            Requested lead dates: {data.date_range.start_date ?? "Not set"} to{" "}
            {data.date_range.end_date ?? "Not set"}
            {data.date_range.timezone && ` (${data.date_range.timezone})`}.
          </p>
          <p>
            {data.actual_date_range
              ? `Results cover ${data.actual_date_range.start_date} to ${data.actual_date_range.end_date}.`
              : "No covered reporting period is available yet."}
          </p>
          <div className="results-grid">
            <section className="card" aria-label="Lead conversions">
              <h2>How many leads become paying customers?</h2>
              <p className="result-number">
                {data.leads.converted_count ?? "—"}{" "}
                <span>
                  of {data.leads.verified_count ?? "—"} verified people
                </span>
              </p>
              <p>
                {formatPercent(
                  data.leads.conversion_rate === null
                    ? null
                    : data.leads.conversion_rate * 100,
                )}{" "}
                converted so far
              </p>
              <Availability
                status={data.leads.status}
                reason={data.leads.reason}
              />
              <p>
                {data.leads.unverified_submission_count ?? "—"} unverified form
                submissions
              </p>
              <p>
                Unverified submissions cannot be reliably matched and are
                excluded from the percentage. People who already paid before
                their first retained lead are excluded.
              </p>
            </section>
            <section className="card" aria-label="Ad spend and revenue">
              <h2>Ad spend and revenue from those leads</h2>
              <h3>Instant Form ad spend</h3>
              <p className="result-number">{formatMoney(data.spend.money)}</p>
              <Availability
                status={data.spend.status}
                reason={data.spend.reason}
              />
              <h3>Matched customer revenue</h3>
              <p className="result-number">{formatMoney(data.revenue.money)}</p>
              <Availability
                status={data.revenue.status}
                reason={data.revenue.reason}
              />
              <p>
                Gross completed Square payments, including deposits, balances,
                tax and tips. Refunds are not subtracted. Later payments count
                toward the original lead dates.
              </p>
            </section>
          </div>
          <p>
            Payments checked through:{" "}
            {formatTimestamp(
              data.payments_checked_through,
              data.date_range.timezone ?? "UTC",
            )}
          </p>
          <p>
            Results updated:{" "}
            {formatTimestamp(
              data.results_updated_at,
              data.date_range.timezone ?? "UTC",
            )}
          </p>
          <p>
            The most recent month may not have all conversions recorded yet.
            Results can grow as leads pay later.
          </p>
          {data.notes.map((note, index) => (
            <p className="muted" key={index}>
              {note}
            </p>
          ))}
          <details>
            <summary>Uploaded date coverage</summary>
            <p>
              Lead exports:{" "}
              {data.lead_uploaded_periods
                .map((p) => `${p.start_date} to ${p.end_date}`)
                .join("; ") || "Not uploaded"}
            </p>
            <p>
              Spend exports:{" "}
              {data.spend_uploaded_periods
                .map((p) => `${p.start_date} to ${p.end_date}`)
                .join("; ") || "Not uploaded"}
            </p>
          </details>
        </>
      )}
    </>
  );
}
