import { Schema } from "effect";
import { UtcTimestamp } from "./connectionSchemas";
import { MoneySchema } from "./dashboardSchemas";
const payment = {
  id: Schema.String,
  completed_at: UtcTimestamp,
  amount: MoneySchema,
};
export const PaymentIssueSchema = Schema.Union(
  Schema.Struct({
    ...payment,
    category: Schema.Literal("unmatched"),
    reason: Schema.Literal(
      "customer_not_linked",
      "no_usable_customer_identifier",
    ),
  }),
  Schema.Struct({
    ...payment,
    category: Schema.Literal("delivery_attention"),
    reason: Schema.Literal("delivery_failed", "delivery_outcome_unknown"),
  }),
);
export const PaymentIssuesSchema = Schema.Struct({
  issues: Schema.Array(PaymentIssueSchema),
  next_cursor: Schema.NullOr(Schema.String),
});
export type PaymentIssue = typeof PaymentIssueSchema.Type;
export type PaymentIssues = typeof PaymentIssuesSchema.Type;
export type IssueCategory = PaymentIssue["category"];
