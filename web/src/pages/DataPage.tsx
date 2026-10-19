import { useCallback, useEffect, useRef } from "react";
import type { ReportingApi } from "../api/ReportingApi";
import type { ReportingSources } from "../api/reportingSchemas";
import type { ConnectionsApi } from "../api/ConnectionsApi";
import type { Connections } from "../api/connectionSchemas";
import { useApiRequest, type ApiAccess } from "../hooks/useApiRequest";
import { AuthorizeButton } from "../components/AuthorizeButton";
import { ReportUploadPanel } from "../components/ReportUploadPanel";
import { RequestError } from "../components/RequestError";
import { formatTimestamp } from "../format";
export function DataPage({
  api,
  connectionsApi,
  access,
  search,
  authorizeNavigation,
}: {
  readonly api: ReportingApi;
  readonly connectionsApi: ConnectionsApi;
  readonly access: ApiAccess;
  readonly search: string;
  readonly authorizeNavigation: (url: string) => void;
}) {
  const sources = useApiRequest<ReportingSources>(access);
  const connections = useApiRequest<Connections>(access);
  const { run: readSources } = sources;
  const { run: readConnections } = connections;
  const reload = useCallback(() => {
    void readSources((token, signal) => api.sources(token, signal));
  }, [api, readSources]);
  const reloadConnections = useCallback(() => {
    void readConnections((token, signal) => connectionsApi.get(token, signal));
  }, [connectionsApi, readConnections]);
  const pendingSince = useRef<number | null>(null);
  const checkStatus = useCallback(() => {
    pendingSince.current = null;
    reload();
  }, [reload]);
  useEffect(reload, [reload]);
  useEffect(reloadConnections, [reloadConnections]);
  const square = sources.data?.square;
  const waitingForMatching = sources.data
    ? hasUnmatchedUpload(sources.data)
    : false;
  useEffect(() => {
    if (!waitingForMatching) {
      pendingSince.current = null;
      return;
    }
    pendingSince.current ??= Date.now();
    if (sources.status === "loading") return;
    // Import and matching workers are independent; allow their startup gap, but
    // do not poll forever if a worker is unavailable. Manual checking resets this.
    const timer = setTimeout(() => {
      if (Date.now() - pendingSince.current! < 20 * 60 * 1000) reload();
    }, 5000);
    return () => clearTimeout(timer);
  }, [waitingForMatching, square, sources.status, reload]);
  const callback = new URLSearchParams(search);
  const connection = connections.data?.square;
  return (
    <>
      <p>
        Connect Square once, then upload your Facebook lead and ad-spend
        exports. No Facebook login is needed here.
      </p>
      {callback.get("provider") === "square" &&
        callback.get("result") === "connected" && (
          <p role="status">
            Square connected. Payment matching runs automatically.
          </p>
        )}
      {callback.get("provider") === "square" &&
        callback.get("result") === "failed" && (
          <p role="alert">
            Square authorization was not completed. Try connecting again.
          </p>
        )}
      <section className="card">
        <h2>Square payments</h2>
        <RequestError error={connections.error} onRetry={reloadConnections} />
        {connections.status === "loading" && !connection && (
          <p role="status">Checking Square connection…</p>
        )}
        {connection && (
          <>
            <p>
              {connection.status === "connected"
                ? `Connected${connection.merchant_name ? ` to ${connection.merchant_name}` : ""}`
                : connection.status === "needs_reauthorization"
                  ? "Reconnect Square to resume matching."
                  : "Connect Square to match leads to payments."}
            </p>
            <AuthorizeButton
              provider="square"
              reconnect={connection.status !== "disconnected"}
              api={connectionsApi}
              access={access}
              authorizeNavigation={authorizeNavigation}
            />
          </>
        )}
        {square && (
          <>
            <p>
              Payments checked through:{" "}
              {formatTimestamp(
                square.payments_checked_through,
                sources.data?.timezone ?? "UTC",
              )}
            </p>
            <p>
              {waitingForMatching
                ? "New leads are saved. Waiting for Square matching to complete…"
                : paymentStatusText[square.status]}
            </p>
          </>
        )}
        <button
          type="button"
          className="quiet-button"
          disabled={sources.status === "loading"}
          onClick={checkStatus}
        >
          Refresh status
        </button>
      </section>
      <RequestError
        error={sources.error}
        onRetry={reload}
        retryLabel="Retry data status"
      />
      {!sources.data && sources.status === "loading" && (
        <p role="status">Loading upload status…</p>
      )}
      {sources.data && (
        <div className="upload-grid">
          {(["leads", "spend"] as const).map((kind) => (
            <ReportUploadPanel
              key={kind}
              kind={kind}
              api={api}
              access={access}
              sources={sources.data!}
              onPublished={checkStatus}
            />
          ))}
        </div>
      )}
    </>
  );
}

const paymentStatusText: Record<ReportingSources["square"]["status"], string> =
  {
    processing: "Matching payments…",
    current: "Payment results are current.",
    stale:
      "Showing the last completed results. Payment matching needs to refresh.",
    failed: "Payment matching could not finish. Your uploads are saved.",
    not_started:
      "Matching begins after leads are uploaded and Square is connected.",
  };

function hasUnmatchedUpload(sources: ReportingSources) {
  const { square, leads } = sources;
  if (square.reason && square.reason !== "refresh_overdue") return false;
  if (square.status === "processing") return true;
  if (!leads.last_successful_import_at) return false;
  // A complete refresh snapshots time after it begins. A later lead publication
  // therefore cannot be included in the previously checked payment history.
  return (
    !square.payments_checked_through ||
    Date.parse(square.payments_checked_through) <
      Date.parse(leads.last_successful_import_at)
  );
}
