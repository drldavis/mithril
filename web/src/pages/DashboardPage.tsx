import { useCallback, useEffect } from "react";
import type { DashboardApi } from "../api/DashboardApi";
import type { Dashboard } from "../api/dashboardSchemas";
import { useApiRequest, type ApiAccess } from "../hooks/useApiRequest";
import { rangeQuery, type DateRange } from "../dates";
import { MetaPerformanceCard } from "../components/MetaPerformanceCard";
import {
  SquareCoverageCard,
  type ReviewLink,
} from "../components/SquareCoverageCard";
import { RequestError } from "../components/RequestError";
import { followAppLink } from "../navigation";
export function DashboardPage({
  api,
  access,
  range,
}: {
  readonly api: DashboardApi;
  readonly access: ApiAccess;
  readonly range: DateRange;
}) {
  const { run, status, data, error } = useApiRequest<Dashboard>(access);
  const { start_date, end_date } = range;
  const load = useCallback(
    () =>
      void run((token, signal) =>
        api.get({ start_date, end_date }, token, signal),
      ),
    [api, run, start_date, end_date],
  );
  useEffect(load, [load]);
  useEffect(() => {
    if (!data) return;
    const id = window.history.state?.returnFocus;
    if (typeof id === "string" && id.startsWith("review-")) {
      document.getElementById(id)?.focus();
      window.history.replaceState(
        { ...window.history.state, returnFocus: undefined },
        "",
      );
    }
  }, [data]);
  const review: ReviewLink = {
    href: (category) =>
      `/payment-issues?${rangeQuery(range)}&category=${category}`,
    onClick: (event, category) => {
      if (
        event.button !== 0 ||
        event.metaKey ||
        event.ctrlKey ||
        event.shiftKey ||
        event.altKey
      )
        return;
      window.history.replaceState(
        { ...window.history.state, returnFocus: `review-${category}` },
        "",
      );
      followAppLink(event, {
        reportingTimezone: data?.date_range.timezone,
        range: rangeQuery(range),
      });
    },
  };
  if (status === "idle" || status === "loading")
    return <p role="status">Loading dashboard…</p>;
  if (error)
    return (
      <>
        <RequestError
          error={error}
          onRetry={load}
          retryLabel="Retry dashboard"
        />
        {error._tag === "InvalidDateRange" && (
          <p>Use the date fields above to choose new dates.</p>
        )}
      </>
    );
  if (!data) return null;
  return (
    <div className="grid gap-[1.3rem] dashboard:gap-[clamp(0.5rem,1.2vh,1rem)] dashboard-compact:gap-[0.4rem] dashboard-short:gap-1">
      <p className="mt-0 mb-[0.4rem] text-[0.875rem] text-muted dashboard:m-0 dashboard-compact:leading-[1.2]">
        Reporting timezone: {data.date_range.timezone} · Inclusive dates:{" "}
        {data.date_range.start_date} – {data.date_range.end_date}
      </p>
      <MetaPerformanceCard
        meta={data.meta}
        timezone={data.date_range.timezone}
        connectionsHref={`/connections?${rangeQuery(range)}`}
      />
      <SquareCoverageCard
        square={data.square}
        timezone={data.date_range.timezone}
        connectionsHref={`/connections?${rangeQuery(range)}`}
        review={review}
      />
    </div>
  );
}
