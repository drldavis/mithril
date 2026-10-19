import { DashboardSchema } from "./dashboardSchemas";
import { requestJson, type Fetch } from "./http";
import { rangeQuery, type DateRange } from "../dates";
export function makeDashboardApi(fetcher: Fetch = fetch) {
  return {
    get: (range: DateRange | null, token: string, signal?: AbortSignal) =>
      requestJson(fetcher, {
        path: `/api/v1/dashboard${range ? `?${rangeQuery(range)}` : ""}`,
        token,
        signal,
        schema: DashboardSchema,
      }),
  };
}
export type DashboardApi = ReturnType<typeof makeDashboardApi>;
