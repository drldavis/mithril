import { useEffect, useRef } from "react";
import type { ConnectionsApi } from "../api/ConnectionsApi";
import type { ApiAccess } from "../hooks/useApiRequest";
import { followAppLink, navigate, useLocation } from "../navigation";
import { ConnectionsPage } from "../pages/ConnectionsPage";

import type { DashboardApi } from "../api/DashboardApi";
import type { PaymentIssuesApi } from "../api/PaymentIssuesApi";
import type { Connections } from "../api/connectionSchemas";
import { useApiRequest } from "../hooks/useApiRequest";
import { last30Days, rangeQuery, readRange, type DateRange } from "../dates";
import { DateRangeControl } from "./DateRangeControl";
import { DashboardPage } from "../pages/DashboardPage";
import { PaymentIssuesPage } from "../pages/PaymentIssuesPage";

interface ProtectedShellProps {
  readonly tenantName: string;
  readonly onSignOut: () => Promise<void>;
  readonly connectionsApi: ConnectionsApi;
  readonly dashboardApi: DashboardApi;
  readonly paymentIssuesApi: PaymentIssuesApi;
  readonly access: ApiAccess;
  readonly authorizeNavigation: (url: string) => void;
}

export function ProtectedShell({
  tenantName,
  onSignOut,
  connectionsApi,
  dashboardApi,
  paymentIssuesApi,
  access,
  authorizeNavigation,
}: ProtectedShellProps) {
  const location = useLocation();
  const url = new URL(location, window.location.origin);
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    heading.current?.focus();
  }, [location]);
  let pageTitle = "Page not found";
  if (url.pathname === "/connections") pageTitle = "Connections";
  if (url.pathname === "/app") pageTitle = "Overview";
  if (url.pathname === "/payment-issues")
    pageTitle =
      url.searchParams.get("category") === "delivery_attention"
        ? "Delivery attention"
        : "Unmatched payments";
  const range = new URLSearchParams();
  for (const key of ["start_date", "end_date"]) {
    const value = url.searchParams.get(key);
    if (value) range.set(key, value);
  }
  const navigationQuery = range.size ? `?${range}` : "";
  let pageContent = (
    <p>
      <a href="/app" onClick={followAppLink}>
        Return to Overview
      </a>
    </p>
  );
  if (url.pathname === "/connections") {
    pageContent = (
      <ConnectionsPage
        key={location}
        api={connectionsApi}
        access={access}
        search={url.search}
        authorizeNavigation={authorizeNavigation}
      />
    );
  } else if (url.pathname === "/app" || url.pathname === "/payment-issues") {
    pageContent = (
      <ReportingContent
        key={location}
        url={url}
        connectionsApi={connectionsApi}
        dashboardApi={dashboardApi}
        paymentIssuesApi={paymentIssuesApi}
        access={access}
      />
    );
  }

  return (
    <div
      data-dashboard={url.pathname === "/app" ? "" : undefined}
      className="mx-auto w-[min(77rem,calc(100%-3rem))] pb-16 mobile:w-[calc(100%-2rem)] dashboard:pb-4 dashboard-compact:pb-2 dashboard-short:pb-1"
    >
      <header className="mb-6 flex items-center justify-between gap-6 border-b border-line py-8 mobile:flex-col mobile:items-start mobile:py-5 dashboard:mb-3 dashboard:py-[clamp(0.65rem,1.5vh,1.25rem)] dashboard-compact:py-[0.4rem] dashboard-short:mb-2">
        <div>
          <p className="mb-[0.4rem] text-[0.75rem] font-bold tracking-[0.13em] text-accent uppercase">
            Pineapple Attribution
          </p>
          <h2 className="m-0 text-[1rem] font-medium tracking-normal text-muted">
            {tenantName}
          </h2>
        </div>
        <nav
          className="flex flex-wrap items-center gap-5 mobile:gap-4"
          aria-label="Main navigation"
        >
          <a
            href={`/app${navigationQuery}`}
            onClick={followAppLink}
            className="text-[0.95rem] text-muted no-underline hover:text-link-hover aria-[current=page]:text-white aria-[current=page]:underline aria-[current=page]:decoration-accent aria-[current=page]:underline-offset-[0.6rem]"
            aria-current={url.pathname === "/app" ? "page" : undefined}
          >
            Overview
          </a>
          <a
            href={`/connections${navigationQuery}`}
            onClick={followAppLink}
            className="text-[0.95rem] text-muted no-underline hover:text-link-hover aria-[current=page]:text-white aria-[current=page]:underline aria-[current=page]:decoration-accent aria-[current=page]:underline-offset-[0.6rem]"
            aria-current={url.pathname === "/connections" ? "page" : undefined}
          >
            Connections
          </a>
          <button
            type="button"
            className="border-line bg-transparent text-quiet [&:hover:not(:disabled):not([aria-disabled=true])]:bg-surface-hover"
            onClick={() => void onSignOut()}
          >
            Sign out
          </button>
        </nav>
      </header>
      <main className="dashboard:grid dashboard:grid-cols-[auto_minmax(0,1fr)] dashboard:items-center dashboard:gap-x-4 dashboard:gap-y-3 dashboard-compact:gap-y-2 dashboard:[&>:not(h1,[data-date-control])]:col-span-full">
        <h1
          ref={heading}
          tabIndex={-1}
          className="mb-6 focus:outline-none dashboard:m-0 dashboard:text-[2rem]"
        >
          {pageTitle}
        </h1>
        {pageContent}
      </main>
    </div>
  );
}

function ReportingContent({
  url,
  connectionsApi,
  dashboardApi,
  paymentIssuesApi,
  access,
}: {
  readonly url: URL;
  readonly connectionsApi: ConnectionsApi;
  readonly dashboardApi: DashboardApi;
  readonly paymentIssuesApi: PaymentIssuesApi;
  readonly access: ApiAccess;
}) {
  const connections = useApiRequest<Connections>(access);
  const { run } = connections;
  useEffect(() => {
    void run((token, signal) => connectionsApi.get(token, signal));
  }, [run, connectionsApi]);
  const parsed = readRange(url.search);
  const ready =
    connections.status === "success" || connections.status === "error";
  const timezone = ready
    ? (connections.data?.meta.ad_account?.timezone ??
      Intl.DateTimeFormat().resolvedOptions().timeZone)
    : null;
  const category = url.searchParams.get("category");
  const path = url.pathname;
  const search = url.search;
  useEffect(() => {
    if (readRange(search).status !== "missing" || !timezone) return;
    const query = new URLSearchParams(search);
    const range = last30Days(timezone);
    query.set("start_date", range.start_date);
    query.set("end_date", range.end_date);
    navigate(`${path}?${query}`, window.history.state, true);
  }, [search, path, timezone]);
  if (parsed.status === "missing")
    return <p role="status">Choosing reporting dates…</p>;
  const apply = (range: DateRange) => {
    const query = new URLSearchParams(rangeQuery(range));
    if (category) query.set("category", category);
    navigate(`${path}?${query}`);
  };
  const range = parsed.status === "valid" ? parsed.range : null;
  let content = (
    <p
      role="alert"
      className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-error-border bg-error-surface"
    >
      Choose an unmatched or delivery-attention review from Overview.
    </p>
  );
  if (range === null) {
    content = (
      <p
        role="alert"
        className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-error-border bg-error-surface"
      >
        The URL contains invalid dates. Choose a valid range above.
      </p>
    );
  } else if (path === "/app") {
    content = (
      <DashboardPage api={dashboardApi} access={access} range={range} />
    );
  } else if (category === "unmatched" || category === "delivery_attention") {
    content = (
      <PaymentIssuesPage
        api={paymentIssuesApi}
        dashboardApi={dashboardApi}
        access={access}
        range={range}
        category={category}
      />
    );
  }
  return (
    <>
      <DateRangeControl range={range} onApply={apply} />
      {content}
    </>
  );
}
