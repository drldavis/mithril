import { Schema } from "effect";
import { useCallback, useEffect, useRef, useState } from "react";
import type { Fetch } from "../api/MeApi";
import type { ClerkSession } from "../auth/ClerkSession";

const AdAccount = Schema.Struct({
  id: Schema.String,
  name: Schema.String,
  currency: Schema.String,
  timezone: Schema.String,
});
const Dataset = Schema.Struct({ id: Schema.String, name: Schema.String });
const Connection = Schema.Struct({
  meta: Schema.Struct({
    status: Schema.String,
    ad_account: Schema.NullOr(AdAccount),
    dataset: Schema.NullOr(Dataset),
  }),
});
const Assets = Schema.Struct({ ad_accounts: Schema.Array(AdAccount) });
const Authorization = Schema.Struct({ authorization_url: Schema.String });
const Selection = Schema.Struct({
  status: Schema.String,
  ad_account: AdAccount,
  dataset: Dataset,
});

type MetaState = typeof Connection.Type.meta;
type Account = typeof AdAccount.Type;

export function MetaConnection({
  fetcher = fetch,
  session,
}: {
  readonly fetcher?: Fetch;
  readonly session: ClerkSession;
}) {
  const [connection, setConnection] = useState<MetaState | null>(null);
  const [accounts, setAccounts] = useState<readonly Account[]>([]);
  const [accountsLoaded, setAccountsLoaded] = useState(false);
  const [accountID, setAccountID] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const setupInProgress = useRef(false);

  const request = useCallback(
    async (path: string, init?: RequestInit) => {
      const token = await session.getToken();
      if (token === null) throw new Error("Session expired");
      const response = await fetcher(path, {
        ...init,
        headers: {
          Authorization: `Bearer ${token}`,
          ...(init?.body ? { "Content-Type": "application/json" } : {}),
        },
      });
      if (!response.ok) throw new Error("Request failed");
      return response.json() as Promise<unknown>;
    },
    [fetcher, session],
  );

  const saveSelection = useCallback(
    async (adAccountID: string) => {
      const selected = Schema.decodeUnknownSync(Selection)(
        await request("/api/v1/connections/meta/selection", {
          method: "PUT",
          body: JSON.stringify({ ad_account_id: adAccountID }),
        }),
      );
      setConnection(selected);
    },
    [request],
  );

  const load = useCallback(async () => {
    if (setupInProgress.current) return;
    setupInProgress.current = true;
    setBusy(true);
    setError("");
    let failureMessage =
      "Meta connection is temporarily unavailable. Please try again.";
    try {
      const state = Schema.decodeUnknownSync(Connection)(
        await request("/api/v1/connections"),
      ).meta;
      setConnection(state);
      if (
        state.status === "delivery_authorization_required" &&
        state.ad_account !== null
      ) {
        failureMessage = "Could not finish Meta setup. Please try again.";
        await saveSelection(state.ad_account.id);
      }
      if (state.status === "selection_required") {
        setAccountsLoaded(false);
        const assets = Schema.decodeUnknownSync(Assets)(
          await request("/api/v1/connections/meta/assets"),
        );
        setAccounts(assets.ad_accounts);
        setAccountsLoaded(true);
        setAccountID((current) =>
          assets.ad_accounts.some((account) => account.id === current)
            ? current
            : assets.ad_accounts[0]?.id || "",
        );
        if (assets.ad_accounts.length === 1) {
          failureMessage = "Could not finish Meta setup. Please try again.";
          await saveSelection(assets.ad_accounts[0].id);
        }
      }
    } catch {
      setError(failureMessage);
    } finally {
      setupInProgress.current = false;
      setBusy(false);
    }
  }, [request, saveSelection]);

  useEffect(() => {
    const request = window.setTimeout(() => void load(), 0);
    return () => window.clearTimeout(request);
  }, [load]);

  const authorize = async () => {
    setBusy(true);
    setError("");
    try {
      const result = Schema.decodeUnknownSync(Authorization)(
        await request("/api/v1/connections/meta/authorize", {
          method: "POST",
          body: JSON.stringify({ purpose: "setup" }),
        }),
      );
      window.location.assign(result.authorization_url);
    } catch {
      setError("Could not start Meta authorization. Please try again.");
      setBusy(false);
    }
  };

  const select = async () => {
    if (!accountID || setupInProgress.current) return;
    setupInProgress.current = true;
    setBusy(true);
    setError("");
    try {
      await saveSelection(accountID);
    } catch {
      setError("Could not finish Meta setup. Please try again.");
    } finally {
      setupInProgress.current = false;
      setBusy(false);
    }
  };

  const canAuthorize =
    connection?.status === "disconnected" ||
    connection?.status === "needs_reauthorization" ||
    connection?.status === "selection_required" ||
    connection?.status === "delivery_authorization_required" ||
    connection?.status === "connected";
  const authorizationLabel =
    connection?.status === "disconnected" ? "Connect Meta" : "Reconnect Meta";

  return (
    <section className="connection-panel" aria-label="Meta connection">
      <h2>Meta</h2>
      {connection === null ? <p>Loading Meta connection…</p> : null}
      {connection?.status === "connected" ? (
        <p>
          Connected to {connection.ad_account?.name} using{" "}
          {connection.dataset?.name}.
        </p>
      ) : null}
      {connection?.status === "selection_required" ? (
        <>
          {!accountsLoaded ? (
            <p>Loading ad accounts…</p>
          ) : accounts.length === 0 ? (
            <p>No ad accounts are available for this Meta business.</p>
          ) : accounts.length === 1 ? (
            <p role="status">
              {busy
                ? `Finishing Meta setup for ${accounts[0].name}…`
                : `Meta setup for ${accounts[0].name} is not complete.`}
            </p>
          ) : (
            <>
              <p>
                You granted access to multiple ad accounts. Choose which one to
                use with Flywheel.
              </p>
              <label htmlFor="meta-ad-account">Ad account</label>
              <select
                id="meta-ad-account"
                value={accountID}
                disabled={busy}
                onChange={(event) => setAccountID(event.target.value)}
              >
                {accounts.map((account) => (
                  <option key={account.id} value={account.id}>
                    {account.name}
                  </option>
                ))}
              </select>
              <button
                type="button"
                disabled={busy}
                onClick={() => void select()}
              >
                Continue
              </button>
            </>
          )}
        </>
      ) : null}
      {connection?.status === "delivery_authorization_required" ? (
        <p>
          Flywheel Purchases is ready. Finishing Meta setup for conversion
          delivery…
        </p>
      ) : null}
      {canAuthorize ? (
        <button type="button" disabled={busy} onClick={() => void authorize()}>
          {authorizationLabel}
        </button>
      ) : null}
      {error ? (
        <p role="alert">
          {error}{" "}
          <button type="button" disabled={busy} onClick={() => void load()}>
            Retry
          </button>
        </p>
      ) : null}
    </section>
  );
}
