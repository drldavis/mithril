import { Schema } from "effect";
import { useCallback, useEffect, useState } from "react";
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

  const load = useCallback(async () => {
    setError("");
    try {
      const state = Schema.decodeUnknownSync(Connection)(
        await request("/api/v1/connections"),
      ).meta;
      setConnection(state);
      if (state.status === "selection_required") {
        setAccountsLoaded(false);
        const assets = Schema.decodeUnknownSync(Assets)(
          await request("/api/v1/connections/meta/assets"),
        );
        setAccounts(assets.ad_accounts);
        setAccountsLoaded(true);
        setAccountID((current) => current || assets.ad_accounts[0]?.id || "");
      }
    } catch {
      setError("Meta connection is temporarily unavailable. Please try again.");
    }
  }, [request]);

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
          body: "{}",
        }),
      );
      window.location.assign(result.authorization_url);
    } catch {
      setError("Could not start Meta authorization. Please try again.");
      setBusy(false);
    }
  };

  const select = async () => {
    if (!accountID) return;
    setBusy(true);
    setError("");
    try {
      const selected = Schema.decodeUnknownSync(Selection)(
        await request("/api/v1/connections/meta/selection", {
          method: "PUT",
          body: JSON.stringify({ ad_account_id: accountID }),
        }),
      );
      setConnection(selected);
    } catch {
      setError("Could not finish Meta setup. Please try again.");
    } finally {
      setBusy(false);
    }
  };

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
          <p>
            Choose the ad account for reporting. Flywheel will set up its own
            Purchases dataset.
          </p>
          {!accountsLoaded ? (
            <p>Loading ad accounts…</p>
          ) : accounts.length === 0 ? (
            <p>No ad accounts are available for this Meta business.</p>
          ) : (
            <>
              <label htmlFor="meta-ad-account">Ad account</label>
              <select
                id="meta-ad-account"
                value={accountID}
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
      {connection?.status === "disconnected" ||
      connection?.status === "needs_reauthorization" ||
      connection?.status === "connected" ? (
        <button type="button" disabled={busy} onClick={() => void authorize()}>
          {connection.status === "connected"
            ? "Reconnect Meta"
            : "Connect Meta"}
        </button>
      ) : null}
      {error ? (
        <p role="alert">
          {error}{" "}
          <button type="button" onClick={() => void load()}>
            Retry
          </button>
        </p>
      ) : null}
    </section>
  );
}
