import { useEffect, useRef } from "react";
import type { ConnectionsApi } from "../api/ConnectionsApi";
import type { DashboardApi } from "../api/DashboardApi";
import type { ReportingApi } from "../api/ReportingApi";
import type { ApiAccess } from "../hooks/useApiRequest";
import { followAppLink, useLocation } from "../navigation";
import { readRange } from "../dates";
import { DataPage } from "../pages/DataPage";
import { DashboardPage } from "../pages/DashboardPage";
interface ProtectedShellProps {
  readonly tenantName: string;
  readonly onSignOut: () => Promise<void>;
  readonly connectionsApi: ConnectionsApi;
  readonly dashboardApi: DashboardApi;
  readonly reportingApi: ReportingApi;
  readonly access: ApiAccess;
  readonly authorizeNavigation: (url: string) => void;
}
export function ProtectedShell({
  tenantName,
  onSignOut,
  connectionsApi,
  dashboardApi,
  reportingApi,
  access,
  authorizeNavigation,
}: ProtectedShellProps) {
  const location = useLocation();
  const url = new URL(location, window.location.origin);
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current?.focus(), [location]);
  const isData = url.pathname === "/data" || url.pathname === "/connections";
  const isOverview = url.pathname === "/app";
  const query = new URLSearchParams();
  for (const name of ["start_date", "end_date"]) {
    const value = url.searchParams.get(name);
    if (value) query.set(name, value);
  }
  const suffix = query.size ? `?${query}` : "";
  const parsed = readRange(url.search);
  return (
    <div className="workspace">
      <header className="site-header">
        <div>
          <p className="eyebrow">Flywheel</p>
          <h2 className="tenant-name">{tenantName}</h2>
        </div>
        <nav aria-label="Main navigation">
          <a
            href={`/app${suffix}`}
            onClick={followAppLink}
            aria-current={isOverview ? "page" : undefined}
          >
            Overview
          </a>
          <a
            href={`/data${suffix}`}
            onClick={followAppLink}
            aria-current={isData ? "page" : undefined}
          >
            Data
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
          {isData ? "Data" : isOverview ? "Overview" : "Page not found"}
        </h1>
        {isData ? (
          <DataPage
            key={location}
            api={reportingApi}
            connectionsApi={connectionsApi}
            access={access}
            search={url.search}
            authorizeNavigation={authorizeNavigation}
          />
        ) : isOverview ? (
          <DashboardPage
            key={location}
            api={dashboardApi}
            access={access}
            range={parsed.status === "valid" ? parsed.range : null}
            invalid={parsed.status === "invalid"}
          />
        ) : (
          <a href="/app" onClick={followAppLink}>
            Return to Overview
          </a>
        )}
      </main>
    </div>
  );
}
