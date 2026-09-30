import type { Effect } from "effect";
import type { ApiFailure } from "./ApiError";
import { requestJson, type Fetch } from "./http";
import { MeResponseSchema, type MeResponse } from "./schemas";

export type { Fetch } from "./http";
export interface MeApi {
  readonly get: (
    token: string,
    signal?: AbortSignal,
  ) => Effect.Effect<MeResponse, ApiFailure>;
}
export function makeMeApi(fetcher: Fetch = fetch): MeApi {
  return {
    get: (token, signal) =>
      requestJson(fetcher, {
        path: "/api/v1/me",
        token,
        signal,
        schema: MeResponseSchema,
      }),
  };
}
