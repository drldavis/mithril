import { Effect, Either } from "effect";
import { useCallback, useEffect, useRef, useState } from "react";
import {
  ServiceUnavailable,
  Unauthenticated,
  type ApiFailure,
  type Forbidden,
} from "../api/ApiError";

export interface ApiAccess {
  readonly getToken: () => Promise<string | null>;
  readonly onAuthFailure: (
    failure: Unauthenticated | Forbidden,
  ) => Promise<void>;
}
type Operation<A> = (
  token: string,
  signal: AbortSignal,
) => Effect.Effect<A, ApiFailure>;
interface RequestState<A> {
  readonly status: "idle" | "loading" | "success" | "error";
  readonly data: A | null;
  readonly error: ApiFailure | null;
}

export function useApiRequest<A>({ getToken, onAuthFailure }: ApiAccess) {
  const [state, setState] = useState<RequestState<A>>({
    status: "idle",
    data: null,
    error: null,
  });
  const activeRequest = useRef<AbortController | null>(null);
  const cancel = useCallback(() => {
    activeRequest.current?.abort();
    activeRequest.current = null;
  }, []);
  useEffect(() => cancel, [cancel, getToken, onAuthFailure]);

  const run = useCallback(
    async (operation: Operation<A>, onSuccess?: (value: A) => void) => {
      cancel();
      const controller = new AbortController();
      activeRequest.current = controller;
      const isCurrent = () =>
        activeRequest.current === controller && !controller.signal.aborted;
      setState((previous) => ({
        status: "loading",
        data: previous.data,
        error: null,
      }));
      const fail = async (error: ApiFailure) => {
        if (!isCurrent()) return;
        setState((previous) => ({
          status: "error",
          data: previous.data,
          error,
        }));
        if (error._tag === "Unauthenticated" || error._tag === "Forbidden")
          await onAuthFailure(error);
      };
      let token: string | null;
      try {
        token = await getToken();
      } catch {
        await fail(new ServiceUnavailable());
        return;
      }
      if (!isCurrent()) return;
      if (token === null) {
        await fail(new Unauthenticated());
        return;
      }
      const result = await Effect.runPromise(
        Effect.either(operation(token, controller.signal)),
      );
      if (!isCurrent()) return;
      if (Either.isLeft(result)) {
        await fail(result.left);
        return;
      }
      setState({ status: "success", data: result.right, error: null });
      onSuccess?.(result.right);
    },
    [cancel, getToken, onAuthFailure],
  );
  const reset = useCallback(() => {
    cancel();
    setState({ status: "idle", data: null, error: null });
  }, [cancel]);
  return { ...state, run, cancel, reset };
}
