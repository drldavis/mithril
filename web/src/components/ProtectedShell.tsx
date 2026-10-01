import type { Fetch } from "../api/MeApi";
import type { ClerkSession } from "../auth/ClerkSession";
import { MetaConnection } from "./MetaConnection";
import { SquareConnection } from "./SquareConnection";

interface ProtectedShellProps {
  readonly tenantName: string;
  readonly onSignOut: () => Promise<void>;
  readonly fetcher?: Fetch;
  readonly session: ClerkSession;
}

export function ProtectedShell({
  tenantName,
  onSignOut,
  fetcher,
  session,
}: ProtectedShellProps) {
  return (
    <main className="app-shell">
      <p className="eyebrow">Pineapple Attribution</p>
      <h1>{tenantName}</h1>
      {window.location.pathname === "/connections" ? (
        <>
          <SquareConnection fetcher={fetcher} session={session} />
          <MetaConnection fetcher={fetcher} session={session} />
        </>
      ) : (
        <p>
          <a href="/connections">Manage connections</a>
        </p>
      )}
      <button type="button" onClick={() => void onSignOut()}>
        Sign out
      </button>
    </main>
  );
}
