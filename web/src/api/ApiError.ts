import { Data } from "effect";

export class Unauthenticated extends Data.TaggedError("Unauthenticated") {}

export class Forbidden extends Data.TaggedError("Forbidden") {}

export class ServiceUnavailable extends Data.TaggedError(
  "ServiceUnavailable",
) {}

export class UnexpectedResponse extends Data.TaggedError(
  "UnexpectedResponse",
) {}

export class InvalidRequest extends Data.TaggedError("InvalidRequest") {}
export class InvalidDateRange extends Data.TaggedError("InvalidDateRange") {}
export class ConnectionNotReady extends Data.TaggedError(
  "ConnectionNotReady",
) {}
export class AssetUnavailable extends Data.TaggedError("AssetUnavailable") {}
export class ProviderUnavailable extends Data.TaggedError(
  "ProviderUnavailable",
) {}

export type ApiFailure =
  | Unauthenticated
  | Forbidden
  | ServiceUnavailable
  | UnexpectedResponse
  | InvalidRequest
  | InvalidDateRange
  | ConnectionNotReady
  | AssetUnavailable
  | ProviderUnavailable
  | PreviewChanged
  | PreviewExpired
  | IdempotencyConflict
  | UploadTooLarge
  | UnsupportedMediaType;

export class PreviewChanged extends Data.TaggedError("PreviewChanged") {}
export class PreviewExpired extends Data.TaggedError("PreviewExpired") {}
export class IdempotencyConflict extends Data.TaggedError(
  "IdempotencyConflict",
) {}
export class UploadTooLarge extends Data.TaggedError("UploadTooLarge") {}
export class UnsupportedMediaType extends Data.TaggedError(
  "UnsupportedMediaType",
) {}
