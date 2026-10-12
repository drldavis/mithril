import { Effect, Schema } from "effect";
import {
  PreviewChanged,
  PreviewExpired,
  IdempotencyConflict,
  UploadTooLarge,
  UnsupportedMediaType,
  AssetUnavailable,
  ConnectionNotReady,
  Forbidden,
  InvalidDateRange,
  InvalidRequest,
  ProviderUnavailable,
  ServiceUnavailable,
  Unauthenticated,
  UnexpectedResponse,
  type ApiFailure,
} from "./ApiError";
import { ApiErrorEnvelopeSchema } from "./schemas";

export type Fetch = (
  input: RequestInfo | URL,
  init?: RequestInit,
) => Promise<Response>;

interface JsonRequest<A, I> {
  readonly path: string;
  readonly token: string;
  readonly schema: Schema.Schema<A, I>;
  readonly method?: "POST" | "PUT";
  readonly body?: unknown;
  readonly form?: FormData;
  readonly headers?: Record<string, string>;
  readonly successStatus?: 200 | 202;
  readonly signal?: AbortSignal;
}

export function requestJson<A, I>(
  fetcher: Fetch,
  request: JsonRequest<A, I>,
): Effect.Effect<A, ApiFailure> {
  return Effect.gen(function* () {
    const headers: Record<string, string> = {
      ...request.headers,
      Authorization: `Bearer ${request.token}`,
    };
    const init: RequestInit = { headers };
    if (request.signal) init.signal = request.signal;
    if (request.method) {
      init.method = request.method;
      if (request.form) init.body = request.form;
      else {
        headers["Content-Type"] = "application/json";
        init.body = JSON.stringify(request.body);
      }
    }
    const response = yield* Effect.tryPromise({
      try: () => fetcher(request.path, init),
      catch: () => new ServiceUnavailable(),
    });
    const body = yield* Effect.tryPromise({
      try: () => response.json() as Promise<unknown>,
      catch: () => new UnexpectedResponse(),
    });
    if (response.status === (request.successStatus ?? 200)) {
      return yield* Schema.decodeUnknown(request.schema)(body).pipe(
        Effect.mapError(() => new UnexpectedResponse()),
      );
    }
    const envelope = yield* Schema.decodeUnknown(ApiErrorEnvelopeSchema)(
      body,
    ).pipe(Effect.mapError(() => new UnexpectedResponse()));
    return yield* Effect.fail(
      responseFailure(response.status, envelope.error.code),
    );
  });
}

function responseFailure(status: number, code: string): ApiFailure {
  switch (`${status}:${code}`) {
    case "409:preview_changed":
      return new PreviewChanged();
    case "410:preview_expired":
      return new PreviewExpired();
    case "409:idempotency_conflict":
      return new IdempotencyConflict();
    case "413:upload_too_large":
      return new UploadTooLarge();
    case "415:unsupported_media_type":
      return new UnsupportedMediaType();
    case "401:unauthenticated":
      return new Unauthenticated();
    case "403:forbidden":
      return new Forbidden();
    case "503:service_unavailable":
      return new ServiceUnavailable();
    case "503:provider_unavailable":
      return new ProviderUnavailable();
    case "400:invalid_request":
      return new InvalidRequest();
    case "400:invalid_date_range":
      return new InvalidDateRange();
    case "409:connection_not_ready":
      return new ConnectionNotReady();
    case "409:asset_unavailable":
      return new AssetUnavailable();
    default:
      return new UnexpectedResponse();
  }
}
