import { useEffect, useRef } from "react";
import type { ConnectionsApi } from "../api/ConnectionsApi";
import type { ApiAccess } from "../hooks/useApiRequest";
import { followAppLink, useLocation } from "../navigation";
import { ConnectionsPage } from "../pages/ConnectionsPage";

interface ProtectedShellProps {
  readonly tenantName: string;
  readonly onSignOut: () => Promise<void>;
  readonly api: ConnectionsApi;
  readonly access: ApiAccess;
  readonly authorizeNavigation: (url: string) => void;
}

export function ProtectedShell({
  tenantName,
  onSignOut,
  api,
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
  const range = new URLSearchParams();
  for (const key of ["start_date", "end_date"]) {
    const value = url.searchParams.get(key);
    if (value) range.set(key, value);
  }
  const rangeQuery = range.size ? `?${range}` : "";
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
        api={api}
        access={access}
        search={url.search}
        authorizeNavigation={authorizeNavigation}
      />
    );
  } else if (url.pathname === "/") {
    pageContent = (
      <section className="card">
        <p>Your attribution workspace is ready.</p>
        <a href={`/connections${rangeQuery}`} onClick={followAppLink}>
          Manage provider connections
        </a>
      </section>
    );
  }
  return (
    <div className="workspace">
      <header className="site-header">
        <div>
          <p className="eyebrow">Pineapple Attribution</p>
          <h2 className="tenant-name">{tenantName}</h2>
        </div>
        <nav aria-label="Main navigation">
          <a
            href={`/${rangeQuery}`}
            onClick={followAppLink}
            aria-current={url.pathname === "/" ? "page" : undefined}
          >
            Overview
          </a>
          <a
            href={`/connections${rangeQuery}`}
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
