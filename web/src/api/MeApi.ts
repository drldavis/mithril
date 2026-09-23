import { Effect, Schema } from "effect";
import {
  Forbidden,
  ServiceUnavailable,
  Unauthenticated,
  UnexpectedResponse,
  type ApiFailure,
} from "./ApiError";
import {
  ApiErrorEnvelopeSchema,
  MeResponseSchema,
  type MeResponse,
} from "./schemas";

export interface MeApi {
  readonly get: (token: string) => Effect.Effect<MeResponse, ApiFailure>;
}

export type Fetch = (
  input: RequestInfo | URL,
  init?: RequestInit,
) => Promise<Response>;

export function makeMeApi(fetcher: Fetch = fetch): MeApi {
  return {
    get: (token) =>
      Effect.gen(function* () {
        const response = yield* Effect.tryPromise({
          try: () =>
            fetcher("/api/v1/me", {
              headers: { Authorization: `Bearer ${token}` },
            }),
          catch: () => new ServiceUnavailable(),
        });
        const body = yield* Effect.tryPromise({
          try: () => response.json() as Promise<unknown>,
          catch: () => new UnexpectedResponse(),
        });

        if (response.ok) {
          return yield* Schema.decodeUnknown(MeResponseSchema)(body).pipe(
            Effect.mapError(() => new UnexpectedResponse()),
          );
        }

        const envelope = yield* Schema.decodeUnknown(ApiErrorEnvelopeSchema)(
          body,
        ).pipe(Effect.mapError(() => new UnexpectedResponse()));

        switch (envelope.error.code) {
          case "unauthenticated":
            return yield* new Unauthenticated();
          case "forbidden":
            return yield* new Forbidden();
          case "service_unavailable":
            return yield* new ServiceUnavailable();
          default:
            return yield* new UnexpectedResponse();
        }
      }),
  };
}
