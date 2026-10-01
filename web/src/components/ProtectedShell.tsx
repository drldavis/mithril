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
  if (url.pathname === "/") pageTitle = "Overview";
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
      <a href="/" onClick={followAppLink}>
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
  } else if (url.pathname === "/" || url.pathname === "/payment-issues") {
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
      className={
        url.pathname === "/" ? "workspace dashboard-workspace" : "workspace"
      }
    >
      <header className="site-header">
        <div>
          <p className="eyebrow">Pineapple Attribution</p>
          <h2 className="tenant-name">{tenantName}</h2>
        </div>
        <nav aria-label="Main navigation">
          <a
            href={`/${navigationQuery}`}
            onClick={followAppLink}
            aria-current={url.pathname === "/" ? "page" : undefined}
          >
            Overview
          </a>
          <a
            href={`/connections${navigationQuery}`}
            onClick={followAppLink}
            aria-current={url.pathname === "/connections" ? "page" : undefined}
          >
            Connections
          </a>
          <button
            type="button"
            className="quiet-button"
            onClick={() => void onSignOut()}
          >
            Sign out
          </button>
        </nav>
      </header>
      <main>
        <h1 ref={heading} tabIndex={-1} className="page-heading">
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
    <p role="alert" className="notice error-notice">
      Choose an unmatched or delivery-attention review from Overview.
    </p>
  );
  if (range === null) {
    content = (
      <p role="alert" className="notice error-notice">
        The URL contains invalid dates. Choose a valid range above.
      </p>
    );
  } else if (path === "/") {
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
