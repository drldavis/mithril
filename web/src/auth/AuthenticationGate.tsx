import { Effect, Either } from "effect";
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import type { ApiFailure } from "../api/ApiError";
import type { Fetch, MeApi } from "../api/MeApi";
import type { MeResponse } from "../api/schemas";
import { ProtectedShell } from "../components/ProtectedShell";
import type { ClerkSession } from "./ClerkSession";

type GateState =
  | { readonly state: "loading" }
  | { readonly state: "ready"; readonly context: MeResponse }
  | { readonly state: "forbidden" }
  | { readonly state: "unavailable" }
  | { readonly state: "failed" }
  | { readonly state: "signingOut" }
  | { readonly state: "signOutFailed" }
  | { readonly state: "signedOut" };

interface AuthenticationGateProps {
  readonly meApi: MeApi;
  readonly fetcher?: Fetch;
  readonly session: ClerkSession;
  readonly signIn: ReactNode;
}

export function AuthenticationGate({
  meApi,
  fetcher,
  session,
  signIn,
}: AuthenticationGateProps) {
  if (!session.isLoaded) {
    return <StatusPanel message="Loading Mithril…" />;
  }
  if (!session.isSignedIn) {
    return signIn;
  }
  if (session.organizationAccess === "loading") {
    return <StatusPanel message="Loading your business…" />;
  }
  if (session.organizationAccess === "missing") {
    return (
      <StatusPanel message="Your account does not have access to an organization." />
    );
  }
  if (session.organizationAccess === "multiple") {
    return (
      <StatusPanel message="Mithril does not support accounts that belong to multiple organizations yet." />
    );
  }
  if (session.organizationAccess === "failed") {
    return (
      <StatusPanel message="Mithril couldn't activate your organization. Please try again later." />
    );
  }

  return (
    <SignedInGate
      key={session.identityKey ?? "signed-in"}
      meApi={meApi}
      fetcher={fetcher}
      session={session}
      signIn={signIn}
    />
  );
}

function SignedInGate({
  meApi,
  fetcher,
  session,
  signIn,
}: AuthenticationGateProps) {
  const [gateState, setGateState] = useState<GateState>({ state: "loading" });
  const operationGeneration = useRef(0);
  const invalidateOperations = useCallback(() => {
    operationGeneration.current++;
  }, []);

  const signOut = useCallback(async () => {
    const generation = ++operationGeneration.current;
    setGateState({ state: "signingOut" });
    try {
      await session.signOut();
    } catch {
      if (generation === operationGeneration.current) {
        setGateState({ state: "signOutFailed" });
      }
      return;
    }
    if (generation === operationGeneration.current) {
      setGateState({ state: "signedOut" });
    }
  }, [session]);

  const loadContext = useCallback(async () => {
    const generation = ++operationGeneration.current;
    setGateState({ state: "loading" });
    try {
      const token = await session.getToken();
      if (generation !== operationGeneration.current) {
        return;
      }
      if (token === null) {
        await signOut();
        return;
      }

      const result = await Effect.runPromise(Effect.either(meApi.get(token)));
      if (generation !== operationGeneration.current) {
        return;
      }
      if (Either.isRight(result)) {
        setGateState({ state: "ready", context: result.right });
        return;
      }
      await handleFailure(result.left, signOut, setGateState);
    } catch {
      if (generation === operationGeneration.current) {
        setGateState({ state: "failed" });
      }
    }
  }, [meApi, session, signOut]);

  useEffect(() => {
    const startRequest = window.setTimeout(() => void loadContext(), 0);
    return () => {
      window.clearTimeout(startRequest);
      invalidateOperations();
    };
  }, [invalidateOperations, loadContext]);

  switch (gateState.state) {
    case "loading":
      return <StatusPanel message="Loading your business…" />;
    case "ready":
      return (
        <ProtectedShell
          tenantName={gateState.context.tenant.name}
          fetcher={fetcher}
          session={session}
          onSignOut={signOut}
        />
      );
    case "forbidden":
      return (
        <StatusPanel message="Your account does not have access to an active organization." />
      );
    case "unavailable":
      return (
        <StatusPanel message="Mithril is temporarily unavailable.">
          <button type="button" onClick={() => void loadContext()}>
            Retry
          </button>
        </StatusPanel>
      );
    case "failed":
      return (
        <StatusPanel message="Something went wrong. Please try again later." />
      );
    case "signingOut":
      return <StatusPanel message="Signing out…" />;
    case "signOutFailed":
      return (
        <StatusPanel message="We couldn't sign you out. Please try again.">
          <button type="button" onClick={() => void signOut()}>
            Retry sign out
          </button>
        </StatusPanel>
      );
    case "signedOut":
      return signIn;
  }
}

async function handleFailure(
  failure: ApiFailure,
  signOut: () => Promise<void>,
  setGateState: (state: GateState) => void,
) {
  switch (failure._tag) {
    case "Unauthenticated":
      await signOut();
      return;
    case "Forbidden":
      setGateState({ state: "forbidden" });
      return;
    case "ServiceUnavailable":
      setGateState({ state: "unavailable" });
      return;
    case "UnexpectedResponse":
      setGateState({ state: "failed" });
  }
}

function StatusPanel({
  children,
  message,
}: {
  readonly children?: ReactNode;
  readonly message: string;
}) {
  return (
    <main className="app-shell status-panel">
      <p>{message}</p>
      {children}
    </main>
  );
}
