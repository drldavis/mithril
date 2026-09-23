import { useAuth, useClerk } from "@clerk/react";
import { useMemo } from "react";

export interface ClerkSession {
  readonly identityKey: string | null;
  readonly isLoaded: boolean;
  readonly isSignedIn: boolean;
  readonly getToken: () => Promise<string | null>;
  readonly signOut: () => Promise<void>;
}

export function useClerkSession(): ClerkSession {
  const { getToken, isLoaded, isSignedIn, orgId, sessionId, userId } =
    useAuth();
  const { signOut } = useClerk();

  return useMemo(
    () => ({
      identityKey:
        isSignedIn === true ? JSON.stringify([sessionId, userId, orgId]) : null,
      isLoaded,
      isSignedIn: isSignedIn === true,
      getToken,
      signOut: () => signOut({ sessionId: sessionId ?? undefined }),
    }),
    [getToken, isLoaded, isSignedIn, orgId, sessionId, signOut, userId],
  );
}
