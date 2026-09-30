import { useCallback, useEffect, useState } from "react";
import type { ConnectionsApi } from "../api/ConnectionsApi";
import type {
  Connections,
  MetaAssets,
  MetaSelection,
  Provider,
} from "../api/connectionSchemas";
import { RequestError } from "../components/RequestError";
import { formatTimestamp } from "../format";
import { useApiRequest, type ApiAccess } from "../hooks/useApiRequest";

interface ConnectionsPageProps {
  readonly api: ConnectionsApi;
  readonly access: ApiAccess;
  readonly search: string;
  readonly authorizeNavigation: (url: string) => void;
}

const statusLabels = {
  disconnected: "Not connected",
  connected: "Connected",
  needs_reauthorization: "Reconnect required",
  selection_required: "Selection required",
};
const freshnessLabels = {
  not_started: "Not started",
  current: "Current",
  stale: "Stale",
  failed: "Failed",
};

export function ConnectionsPage({
  api,
  access,
  search,
  authorizeNavigation,
}: ConnectionsPageProps) {
  const connection = useApiRequest<Connections>(access);
  const { run: loadConnections, cancel } = connection;
  const [confirmedSelection, setConfirmedSelection] =
    useState<MetaSelection | null>(null);
  const [selectionSaved, setSelectionSaved] = useState(false);
  const reload = useCallback(() => {
    void loadConnections(api.get, () => setConfirmedSelection(null));
  }, [loadConnections, api]);
  useEffect(() => {
    const timer = window.setTimeout(reload, 0);
    return () => {
      window.clearTimeout(timer);
      cancel();
    };
  }, [reload, cancel]);

  const resultMessage = authorizationResult(search);
  const data = connection.data;
  const meta =
    data && confirmedSelection
      ? { ...data.meta, ...confirmedSelection }
      : data?.meta;
  return (
    <>
      {resultMessage && (
        <p className="notice" role="status">
          {resultMessage}
        </p>
      )}
      {selectionSaved && (
        <p className="notice" role="status">
          Meta selection saved.
        </p>
      )}
      {(connection.status === "idle" || connection.status === "loading") && (
        <p role="status">Loading connections…</p>
      )}
      <RequestError
        error={connection.error}
        onRetry={reload}
        retryLabel="Retry connections"
      />
      {data && meta && (
        <div className="connection-list">
          <section className="card" aria-labelledby="square-heading">
            <div className="card-heading">
              <h2 id="square-heading">Square</h2>
              <span className="status-badge">
                {statusLabels[data.square.status]}
              </span>
            </div>
            <dl className="details">
              <dt>Merchant</dt>
              <dd>{data.square.merchant_name ?? "Not yet available"}</dd>
              <dt>Sync status</dt>
              <dd>{freshnessLabels[data.square.sync_status]}</dd>
              <dt>Last synced</dt>
              <dd>{formatTimestamp(data.square.last_synced_at)}</dd>
            </dl>
            {data.square.status !== "connected" && (
              <AuthorizeButton
                provider="square"
                reconnect={data.square.status === "needs_reauthorization"}
                api={api}
                access={access}
                authorizeNavigation={authorizeNavigation}
              />
            )}
          </section>
          <section className="card" aria-labelledby="meta-heading">
            <div className="card-heading">
              <h2 id="meta-heading">Meta</h2>
              <span className="status-badge">{statusLabels[meta.status]}</span>
            </div>
            <dl className="details">
              <dt>Ad account</dt>
              <dd>{meta.ad_account?.name ?? "Not selected"}</dd>
              <dt>Dataset</dt>
              <dd>{meta.dataset?.name ?? "Not selected"}</dd>
              {meta.ad_account && (
                <>
                  <dt>Currency</dt>
                  <dd>{meta.ad_account.currency}</dd>
                  <dt>Timezone</dt>
                  <dd>{meta.ad_account.timezone}</dd>
                </>
              )}
              <dt>Reporting status</dt>
              <dd>{freshnessLabels[meta.reporting_status]}</dd>
              <dt>Last reported</dt>
              <dd>
                {formatTimestamp(
                  meta.last_reported_at,
                  meta.ad_account?.timezone,
                )}
              </dd>
            </dl>
            {(meta.status === "disconnected" ||
              meta.status === "needs_reauthorization") && (
              <AuthorizeButton
                provider="meta"
                reconnect={meta.status === "needs_reauthorization"}
                api={api}
                access={access}
                authorizeNavigation={authorizeNavigation}
              />
            )}
            {meta.status === "selection_required" && (
              <MetaAssetSelection
                api={api}
                access={access}
                authorizeNavigation={authorizeNavigation}
                onSaved={(selection) => {
                  setConfirmedSelection(selection);
                  setSelectionSaved(true);
                  reload();
                }}
              />
            )}
          </section>
          <aside className="tracking-status">
            <h2>Tracking</h2>
            <p>
              {data.tracking.status === "active"
                ? `Active since ${formatTimestamp(data.tracking.started_at)}`
                : "Inactive"}
            </p>
          </aside>
        </div>
      )}
    </>
  );
}

function AuthorizeButton({
  provider,
  reconnect,
  api,
  access,
  authorizeNavigation,
}: {
  readonly provider: Provider;
  readonly reconnect: boolean;
  readonly api: ConnectionsApi;
  readonly access: ApiAccess;
  readonly authorizeNavigation: (url: string) => void;
}) {
  const request = useApiRequest<{ readonly authorization_url: string }>(access);
  const [leaving, setLeaving] = useState(false);
  const label = `${reconnect ? "Reconnect" : "Connect"} ${provider === "square" ? "Square" : "Meta"}`;
  const authorize = () => {
    if (request.status === "loading" || leaving) return;
    void request.run(
      (token, signal) => api.authorize(provider, token, signal),
      (response) => {
        setLeaving(true);
        authorizeNavigation(response.authorization_url);
      },
    );
  };
  return (
    <div className="provider-action">
      <button
        type="button"
        disabled={request.status === "loading" || leaving}
        onClick={authorize}
      >
        {label}
      </button>
      {request.status === "loading" && (
        <p role="status">Preparing authorization…</p>
      )}
      {leaving && <p role="status">Opening authorization…</p>}
      <RequestError error={request.error} />
    </div>
  );
}

function MetaAssetSelection({
  api,
  access,
  authorizeNavigation,
  onSaved,
}: {
  readonly api: ConnectionsApi;
  readonly access: ApiAccess;
  readonly authorizeNavigation: (url: string) => void;
  readonly onSaved: (selection: MetaSelection) => void;
}) {
  const assets = useApiRequest<MetaAssets>(access);
  const selection = useApiRequest<MetaSelection>(access);
  const { run: loadAssets, cancel: cancelAssets } = assets;
  const [adAccountId, setAdAccountId] = useState("");
  const [datasetId, setDatasetId] = useState("");
  const { reset: resetSelection } = selection;
  const reload = useCallback(() => {
    setAdAccountId("");
    setDatasetId("");
    resetSelection();
    void loadAssets(api.assets);
  }, [api, loadAssets, resetSelection]);
  useEffect(() => {
    const timer = window.setTimeout(reload, 0);
    return () => {
      window.clearTimeout(timer);
      cancelAssets();
    };
  }, [reload, cancelAssets]);

  const error = selection.error ?? assets.error;
  const needsReconnect = error?._tag === "ConnectionNotReady";
  const assetUnavailable = selection.error?._tag === "AssetUnavailable";
  const loading = assets.status === "loading" || assets.status === "idle";
  const empty =
    assets.data &&
    (assets.data.ad_accounts.length === 0 || assets.data.datasets.length === 0);
  const saving = selection.status === "loading";
  return (
    <div className="asset-selection">
      <h3>Choose your Meta assets</h3>
      <p className="muted">
        Select the ad account and dataset used for delivery and reporting.
      </p>
      {loading && <p role="status">Loading available assets…</p>}
      <RequestError
        error={error}
        onRetry={needsReconnect || saving ? undefined : reload}
        retryLabel="Reload choices"
      />
      {needsReconnect ? (
        <AuthorizeButton
          provider="meta"
          reconnect
          api={api}
          access={access}
          authorizeNavigation={authorizeNavigation}
        />
      ) : (
        <>
          {empty && (
            <p className="notice">
              No selectable{" "}
              {assets.data?.ad_accounts.length === 0
                ? "ad accounts"
                : "datasets"}{" "}
              are available. Check access in Meta, then reload the choices.
            </p>
          )}
          {assets.data && (
            <form
              onSubmit={(event) => {
                event.preventDefault();
                if (
                  !adAccountId ||
                  !datasetId ||
                  saving ||
                  loading ||
                  assetUnavailable ||
                  assets.status === "error"
                )
                  return;
                void selection.run(
                  (token, signal) =>
                    api.select(
                      { ad_account_id: adAccountId, dataset_id: datasetId },
                      token,
                      signal,
                    ),
                  onSaved,
                );
              }}
            >
              <label htmlFor="ad-account">Ad account</label>
              <select
                id="ad-account"
                required
                value={assetUnavailable ? "" : adAccountId}
                disabled={saving || loading || assetUnavailable}
                onChange={(event) => setAdAccountId(event.target.value)}
              >
                <option value="">Select an ad account</option>
                {assets.data.ad_accounts.map((account) => (
                  <option key={account.id} value={account.id}>
                    {account.name} ({account.currency}, {account.timezone})
                  </option>
                ))}
              </select>
              <label htmlFor="dataset">Dataset</label>
              <select
                id="dataset"
                required
                value={assetUnavailable ? "" : datasetId}
                disabled={saving || loading || assetUnavailable}
                onChange={(event) => setDatasetId(event.target.value)}
              >
                <option value="">Select a dataset</option>
                {assets.data.datasets.map((dataset) => (
                  <option key={dataset.id} value={dataset.id}>
                    {dataset.name}
                  </option>
                ))}
              </select>
              <button
                type="submit"
                disabled={
                  !adAccountId ||
                  !datasetId ||
                  saving ||
                  loading ||
                  assetUnavailable ||
                  assets.status === "error"
                }
              >
                Save selection
              </button>
              {saving && <p role="status">Saving selection…</p>}
            </form>
          )}
          {!loading && !saving && !error && (
            <button type="button" className="quiet-button" onClick={reload}>
              Reload choices
            </button>
          )}
        </>
      )}
    </div>
  );
}

function authorizationResult(search: string) {
  const query = new URLSearchParams(search);
  const provider = query.get("provider");
  const result = query.get("result");
  if (
    (provider === "square" || provider === "meta") &&
    result === "failed" &&
    query.get("code") === "authorization_failed"
  ) {
    return `${provider === "square" ? "Square" : "Meta"} authorization was not completed. Try connecting again.`;
  }
  if (provider === "square" && result === "connected")
    return "Returned from Square authorization. Connection status is shown below.";
  if (provider === "meta" && result === "authorized")
    return "Returned from Meta authorization. Choose your assets if setup is required.";
  return null;
}
