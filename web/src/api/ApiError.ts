import { Data } from "effect";

export class Unauthenticated extends Data.TaggedError("Unauthenticated") {}

export class Forbidden extends Data.TaggedError("Forbidden") {}

export class ServiceUnavailable extends Data.TaggedError(
  "ServiceUnavailable",
) {}

export class UnexpectedResponse extends Data.TaggedError(
  "UnexpectedResponse",
) {}

export type ApiFailure =
  Unauthenticated | Forbidden | ServiceUnavailable | UnexpectedResponse;
