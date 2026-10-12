import { useState } from "react";
import type { ConnectionsApi } from "../api/ConnectionsApi";
import { useApiRequest, type ApiAccess } from "../hooks/useApiRequest";
import { RequestError } from "./RequestError";
export function AuthorizeButton({
  provider,
  reconnect,
  api,
  access,
  authorizeNavigation,
}: {
  readonly provider: "square" | "meta";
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
