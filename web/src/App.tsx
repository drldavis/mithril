import { useMemo, type ReactNode } from "react";
import { makeMeApi, type Fetch } from "./api/MeApi";
import { AuthenticationGate } from "./auth/AuthenticationGate";
import type { ClerkSession } from "./auth/ClerkSession";

interface AppProps {
  readonly fetcher?: Fetch;
  readonly session: ClerkSession;
  readonly signIn: ReactNode;
}

export function App({ fetcher, session, signIn }: AppProps) {
  const meApi = useMemo(() => makeMeApi(fetcher), [fetcher]);
  return (
    <AuthenticationGate
      meApi={meApi}
      fetcher={fetcher}
      session={session}
      signIn={signIn}
    />
  );
}
