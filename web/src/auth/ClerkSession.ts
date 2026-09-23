import { useAuth, useClerk, useOrganizationList } from "@clerk/react";
import { useEffect, useMemo, useRef, useState } from "react";

export type OrganizationAccess =
  "loading" | "ready" | "missing" | "multiple" | "failed";

export interface ClerkSession {
  readonly identityKey: string | null;
  readonly isLoaded: boolean;
  readonly isSignedIn: boolean;
  readonly organizationAccess: OrganizationAccess;
  readonly getToken: () => Promise<string | null>;
  readonly signOut: () => Promise<void>;
}

export function useClerkSession(): ClerkSession {
  const { getToken, isLoaded, isSignedIn, orgId, sessionId, userId } =
    useAuth();
  const { signOut } = useClerk();
  const {
    isLoaded: organizationListLoaded,
    setActive,
    userMemberships,
  } = useOrganizationList({ userMemberships: { pageSize: 2 } });
  const activationGeneration = useRef(0);
  const activationAttempt = useRef<{
    readonly generation: number;
    readonly key: string;
  } | null>(null);
  const [failedActivation, setFailedActivation] = useState<string | null>(null);

  const soleOrganizationId =
    organizationListLoaded &&
    !userMemberships.isLoading &&
    userMemberships.count === 1
      ? userMemberships.data[0]?.organization.id
      : undefined;
  const activationKey =
    sessionId !== null && soleOrganizationId !== undefined
      ? JSON.stringify([sessionId, soleOrganizationId])
      : null;

  useEffect(() => {
    if (
      isSignedIn !== true ||
      activationKey === null ||
      setActive === undefined
    ) {
      return;
    }
    if (orgId === soleOrganizationId) {
      if (activationAttempt.current !== null) {
        activationAttempt.current = null;
        activationGeneration.current++;
      }
      return;
    }
    if (activationAttempt.current?.key === activationKey) {
      return;
    }

    const generation = ++activationGeneration.current;
    activationAttempt.current = { generation, key: activationKey };
    setFailedActivation(null);
    void setActive({ organization: soleOrganizationId }).catch(() => {
      if (
        activationAttempt.current?.key === activationKey &&
        activationAttempt.current.generation === generation
      ) {
        setFailedActivation(activationKey);
      }
    });
  }, [activationKey, isSignedIn, orgId, setActive, soleOrganizationId]);

  const organizationAccess = resolveOrganizationAccess({
    activationFailed: failedActivation === activationKey,
    isSignedIn: isSignedIn === true,
    organizationId: orgId,
    organizationListLoaded,
    soleOrganizationId,
    userMembershipCount: userMemberships.count,
    userMembershipsFailed: userMemberships.isError,
    userMembershipsLoading: userMemberships.isLoading,
  });

  return useMemo(
    () => ({
      identityKey:
        isSignedIn === true ? JSON.stringify([sessionId, userId, orgId]) : null,
      isLoaded,
      isSignedIn: isSignedIn === true,
      organizationAccess,
      getToken,
      signOut: () => signOut({ sessionId: sessionId ?? undefined }),
    }),
    [
      getToken,
      isLoaded,
      isSignedIn,
      orgId,
      organizationAccess,
      sessionId,
      signOut,
      userId,
    ],
  );
}

function resolveOrganizationAccess({
  activationFailed,
  isSignedIn,
  organizationId,
  organizationListLoaded,
  soleOrganizationId,
  userMembershipCount,
  userMembershipsFailed,
  userMembershipsLoading,
}: {
  readonly activationFailed: boolean;
  readonly isSignedIn: boolean;
  readonly organizationId: string | null | undefined;
  readonly organizationListLoaded: boolean;
  readonly soleOrganizationId: string | undefined;
  readonly userMembershipCount: number | undefined;
  readonly userMembershipsFailed: boolean;
  readonly userMembershipsLoading: boolean;
}): OrganizationAccess {
  if (!isSignedIn) {
    return "loading";
  }
  if (!organizationListLoaded || userMembershipsLoading) {
    return "loading";
  }
  if (userMembershipsFailed || userMembershipCount === undefined) {
    return "failed";
  }
  if (userMembershipCount === 0) {
    return "missing";
  }
  if (userMembershipCount > 1) {
    return "multiple";
  }
  if (soleOrganizationId === undefined) {
    return "failed";
  }
  if (organizationId === soleOrganizationId) {
    return "ready";
  }
  if (activationFailed) {
    return "failed";
  }
  return "loading";
}
