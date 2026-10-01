import { Schema } from "effect";
import { useCallback, useEffect, useState } from "react";
import type { Fetch } from "../api/MeApi";
import type { ClerkSession } from "../auth/ClerkSession";

const Connection = Schema.Struct({
  square: Schema.Struct({
    status: Schema.Literal(
      "disconnected",
      "connected",
      "needs_reauthorization",
    ),
    merchant_name: Schema.NullOr(Schema.String),
  }),
});
const Authorization = Schema.Struct({ authorization_url: Schema.String });
type SquareState = typeof Connection.Type.square;

export function SquareConnection({
  fetcher = fetch,
  session,
}: {
  readonly fetcher?: Fetch;
  readonly session: ClerkSession;
}) {
  const [connection, setConnection] = useState<SquareState | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const callback = new URLSearchParams(window.location.search);
  const authorizationFailed =
    callback.get("provider") === "square" &&
    callback.get("result") === "failed";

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
    setBusy(true);
    setError("");
    try {
      const result = Schema.decodeUnknownSync(Connection)(
        await request("/api/v1/connections"),
      );
      setConnection(result.square);
    } catch {
      setError("Could not load Square connection. Please try again.");
    } finally {
      setBusy(false);
    }
  }, [request]);

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 0);
    return () => window.clearTimeout(timer);
  }, [load]);

  const authorize = async () => {
    setBusy(true);
    setError("");
    try {
      const result = Schema.decodeUnknownSync(Authorization)(
        await request("/api/v1/connections/square/authorize", {
          method: "POST",
          body: "{}",
        }),
      );
      window.location.assign(result.authorization_url);
    } catch {
      setError("Could not start Square authorization. Please try again.");
      setBusy(false);
    }
  };

  return (
    <section className="connection-panel" aria-label="Square connection">
      <h2>Square</h2>
      {connection === null && !error ? <p>Loading Square connection…</p> : null}
      {connection?.status === "connected" ? (
        <p>Connected to {connection.merchant_name || "Square"}.</p>
      ) : null}
      {connection?.status === "needs_reauthorization" ? (
        <p>Square access needs to be renewed. Reconnect to continue syncing.</p>
      ) : null}
      {connection !== null ? (
        <button type="button" disabled={busy} onClick={() => void authorize()}>
          {connection.status === "disconnected"
            ? "Connect Square"
            : "Reconnect Square"}
        </button>
      ) : null}
      {authorizationFailed ? (
        <p role="alert">
          Square authorization was not completed. Please try again.
        </p>
      ) : null}
      {error ? (
        <p role="alert">
          {error}{" "}
          {connection === null ? (
            <button type="button" disabled={busy} onClick={() => void load()}>
              Retry
            </button>
          ) : null}
        </p>
      ) : null}
    </section>
  );
}
