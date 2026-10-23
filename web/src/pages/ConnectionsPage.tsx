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
  delivery_authorization_required: "Setup incomplete",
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

  const onSaved = useCallback(
    (selection: MetaSelection) => {
      setConfirmedSelection(selection);
      setSelectionSaved(true);
      reload();
    },
    [reload],
  );

  const resultMessage = authorizationResult(search);
  const data = connection.data;
  const meta =
    data && confirmedSelection
      ? { ...data.meta, ...confirmedSelection }
      : data?.meta;
  return (
    <>
      {resultMessage && (
        <p
          className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-info-border bg-info-surface"
          role="status"
        >
          {resultMessage}
        </p>
      )}
      {selectionSaved && (
        <p
          className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-info-border bg-info-surface"
          role="status"
        >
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
        <div className="grid gap-[1.3rem]">
          <section
            className="rounded-2xl border border-line bg-[linear-gradient(115deg,var(--color-surface-raised),var(--color-surface-inset))] p-[clamp(1.25rem,4vw,2.4rem)]"
            aria-labelledby="square-heading"
          >
            <div className="mb-6 flex flex-wrap items-center justify-between gap-4 mobile:items-start dashboard:mb-2 dashboard-compact:mb-[0.35rem] [&_h2]:m-0 dashboard:[&_h2]:text-[clamp(1.15rem,2.4vh,1.6rem)]">
              <h2 id="square-heading">Square</h2>
              <span className="rounded-[2rem] border border-positive-border bg-positive-surface px-[0.8rem] py-[0.35rem] text-[0.875rem] text-positive dashboard-short:py-[0.2rem]">
                {statusLabels[data.square.status]}
              </span>
            </div>
            <dl className="m-0 grid grid-cols-[minmax(7rem,10rem)_minmax(0,1fr)] gap-x-6 gap-y-[0.8rem] mobile:grid-cols-1 mobile:gap-[0.3rem] [&_dt]:text-muted [&_dd]:m-0 [&_dd]:wrap-anywhere mobile:[&_dd]:mb-[0.8rem]">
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
          <section
            className="rounded-2xl border border-line bg-[linear-gradient(115deg,var(--color-surface-raised),var(--color-surface-inset))] p-[clamp(1.25rem,4vw,2.4rem)]"
            aria-labelledby="meta-heading"
          >
            <div className="mb-6 flex flex-wrap items-center justify-between gap-4 mobile:items-start dashboard:mb-2 dashboard-compact:mb-[0.35rem] [&_h2]:m-0 dashboard:[&_h2]:text-[clamp(1.15rem,2.4vh,1.6rem)]">
              <h2 id="meta-heading">Meta</h2>
              <span className="rounded-[2rem] border border-positive-border bg-positive-surface px-[0.8rem] py-[0.35rem] text-[0.875rem] text-positive dashboard-short:py-[0.2rem]">
                {statusLabels[meta.status]}
              </span>
            </div>
            <dl className="m-0 grid grid-cols-[minmax(7rem,10rem)_minmax(0,1fr)] gap-x-6 gap-y-[0.8rem] mobile:grid-cols-1 mobile:gap-[0.3rem] [&_dt]:text-muted [&_dd]:m-0 [&_dd]:wrap-anywhere mobile:[&_dd]:mb-[0.8rem]">
              <dt>Ad account</dt>
              <dd>{meta.ad_account?.name ?? "Not selected"}</dd>
              <dt>Dataset</dt>
              <dd>{meta.dataset?.name ?? "Created during setup"}</dd>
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
            {(meta.status === "selection_required" ||
              meta.status === "delivery_authorization_required") && (
              <MetaSetup
                api={api}
                access={access}
                authorizeNavigation={authorizeNavigation}
                savedAccount={
                  meta.status === "delivery_authorization_required"
                    ? meta.ad_account
                    : null
                }
                onSaved={onSaved}
              />
            )}
          </section>
          <aside className="px-1 py-3 text-muted [&_h2]:mb-[0.4rem] [&_h2]:text-[1rem] [&_h2]:text-foreground">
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
    <div className="mt-6 [&_p]:mt-3">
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

function MetaSetup({
  api,
  access,
  authorizeNavigation,
  savedAccount,
  onSaved,
}: {
  readonly api: ConnectionsApi;
  readonly access: ApiAccess;
  readonly authorizeNavigation: (url: string) => void;
  readonly savedAccount: Connections["meta"]["ad_account"];
  readonly onSaved: (selection: MetaSelection) => void;
}) {
  const assets = useApiRequest<MetaAssets>(access);
  const selection = useApiRequest<MetaSelection>(access);
  const { run: loadAssets, cancel: cancelAssets } = assets;
  const {
    run: saveSelection,
    cancel: cancelSelection,
    reset: resetSelection,
  } = selection;
  const [adAccountId, setAdAccountId] = useState("");
  const save = useCallback(
    (id: string) => {
      void saveSelection(
        (token, signal) => api.select({ ad_account_id: id }, token, signal),
        onSaved,
      );
    },
    [api, saveSelection, onSaved],
  );
  const savedAccountId = savedAccount?.id;
  const reload = useCallback(() => {
    setAdAccountId("");
    resetSelection();
    if (savedAccountId) {
      save(savedAccountId);
      return;
    }
    void loadAssets(api.assets, (available) => {
      if (available.ad_accounts.length === 1) {
        setAdAccountId(available.ad_accounts[0].id);
        save(available.ad_accounts[0].id);
      }
    });
  }, [api, loadAssets, resetSelection, savedAccountId, save]);
  useEffect(() => {
    const timer = window.setTimeout(reload, 0);
    return () => {
      window.clearTimeout(timer);
      cancelAssets();
      cancelSelection();
    };
  }, [reload, cancelAssets, cancelSelection]);

  const error = selection.error ?? assets.error;
  const needsReconnect = error?._tag === "ConnectionNotReady";
  const assetUnavailable = selection.error?._tag === "AssetUnavailable";
  const loading =
    !savedAccount && (assets.status === "loading" || assets.status === "idle");
  const saving = selection.status === "loading";
  const accounts = assets.data?.ad_accounts;
  const automaticAccount =
    savedAccount ?? (accounts?.length === 1 ? accounts[0] : null);
  const retrySetup = automaticAccount !== null && !assetUnavailable;
  let retry: (() => void) | undefined = reload;
  if (retrySetup) retry = () => save(automaticAccount.id);
  if (needsReconnect || saving || (assetUnavailable && savedAccount))
    retry = undefined;
  return (
    <div className="mt-[1.7rem] border-t border-line pt-6 [&_form]:mb-4 [&_form]:grid [&_form]:max-w-[38rem] [&_form]:gap-[0.65rem] [&_select]:mb-3 [&_select]:w-full [&_select]:min-w-0 [&_select]:bg-surface-input [&_select]:text-foreground [&_form_button]:justify-self-start">
      <h3>Finish Meta setup</h3>
      <p className="text-muted">
        Flywheel creates or reuses the Flywheel Purchases dataset and connects
        it to your ad account.
      </p>
      {loading && <p role="status">Loading available ad accounts…</p>}
      {saving && <p role="status">Finishing Meta setup…</p>}
      <RequestError
        error={error}
        onRetry={retry}
        retryLabel={retrySetup ? "Retry setup" : "Reload choices"}
      />
      {automaticAccount && <p>Setting up {automaticAccount.name}.</p>}
      {accounts?.length === 0 && (
        <p className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-info-border bg-info-surface">
          No selectable ad accounts are available. Check access in Meta, then
          reload the choices.
        </p>
      )}
      {!needsReconnect && accounts && !automaticAccount && (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (
              !adAccountId ||
              saving ||
              loading ||
              assetUnavailable ||
              assets.status === "error"
            )
              return;
            save(adAccountId);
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
            {accounts.map((account) => (
              <option key={account.id} value={account.id}>
                {account.name} ({account.currency}, {account.timezone})
              </option>
            ))}
          </select>
          <button
            type="submit"
            disabled={
              !adAccountId ||
              saving ||
              loading ||
              assetUnavailable ||
              assets.status === "error"
            }
          >
            Save selection
          </button>
        </form>
      )}
      {!loading && !saving && !error && !automaticAccount && (
        <button
          type="button"
          className="border-line bg-transparent text-quiet [&:hover:not(:disabled):not([aria-disabled=true])]:bg-surface-hover"
          onClick={reload}
        >
          Reload choices
        </button>
      )}
      {!loading && !saving && (
        <AuthorizeButton
          provider="meta"
          reconnect
          api={api}
          access={access}
          authorizeNavigation={authorizeNavigation}
        />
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
    return "Returned from Meta authorization. Setup progress is shown below.";
  return null;
}
