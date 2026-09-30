import { useMemo, type ReactNode } from "react";
import { makeMeApi, type Fetch } from "./api/MeApi";
import { makeConnectionsApi } from "./api/ConnectionsApi";
import { AuthenticationGate } from "./auth/AuthenticationGate";
import type { ClerkSession } from "./auth/ClerkSession";
import { ProtectedShell } from "./components/ProtectedShell";
import { navigateExternal } from "./navigation";

interface AppProps {
  readonly fetcher?: Fetch;
  readonly session: ClerkSession;
  readonly signIn: ReactNode;
  readonly authorizeNavigation?: (url: string) => void;
}

export function App({
  fetcher,
  session,
  signIn,
  authorizeNavigation = navigateExternal,
}: AppProps) {
  const meApi = useMemo(() => makeMeApi(fetcher), [fetcher]);
  const connectionsApi = useMemo(() => makeConnectionsApi(fetcher), [fetcher]);
  return (
    <AuthenticationGate
      meApi={meApi}
      session={session}
      signIn={signIn}
      renderContent={({ context, signOut, onAuthFailure }) => (
        <ProtectedShell
          tenantName={context.tenant.name}
          onSignOut={signOut}
          api={connectionsApi}
          access={{ getToken: session.getToken, onAuthFailure }}
          authorizeNavigation={authorizeNavigation}
        />
      )}
    />
  );
}
