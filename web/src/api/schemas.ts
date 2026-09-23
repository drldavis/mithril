import { Schema } from "effect";

export const MeResponseSchema = Schema.Struct({
  user: Schema.Struct({
    id: Schema.String,
  }),
  tenant: Schema.Struct({
    id: Schema.String,
    name: Schema.String,
  }),
});

export type MeResponse = typeof MeResponseSchema.Type;

export const ApiErrorEnvelopeSchema = Schema.Struct({
  error: Schema.Struct({
    code: Schema.String,
    message: Schema.String,
    request_id: Schema.String,
  }),
});
