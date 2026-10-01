import { PaymentIssuesSchema, type IssueCategory } from "./paymentIssueSchemas";
import { requestJson, type Fetch } from "./http";
import { rangeQuery, type DateRange } from "../dates";
export function makePaymentIssuesApi(fetcher: Fetch = fetch) {
  return {
    get: (
      range: DateRange,
      category: IssueCategory,
      cursor: string | null,
      token: string,
      signal?: AbortSignal,
    ) => {
      const query = new URLSearchParams(rangeQuery(range));
      query.set("category", category);
      query.set("limit", "50");
      if (cursor !== null) query.set("cursor", cursor);
      return requestJson(fetcher, {
        path: `/api/v1/payment-issues?${query}`,
        token,
        signal,
        schema: PaymentIssuesSchema,
      });
    },
  };
}
export type PaymentIssuesApi = ReturnType<typeof makePaymentIssuesApi>;
