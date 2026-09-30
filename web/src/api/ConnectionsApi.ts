import { requestJson, type Fetch } from "./http";
import {
  AssetsSchema,
  AuthorizationSchema,
  ConnectionsSchema,
  SelectionSchema,
  type Provider,
} from "./connectionSchemas";

export function makeConnectionsApi(fetcher: Fetch = fetch) {
  return {
    get: (token: string, signal?: AbortSignal) =>
      requestJson(fetcher, {
        path: "/api/v1/connections",
        token,
        signal,
        schema: ConnectionsSchema,
      }),
    authorize: (provider: Provider, token: string, signal?: AbortSignal) =>
      requestJson(fetcher, {
        path: `/api/v1/connections/${provider}/authorize`,
        method: "POST",
        body: {},
        token,
        signal,
        schema: AuthorizationSchema,
      }),
    assets: (token: string, signal?: AbortSignal) =>
      requestJson(fetcher, {
        path: "/api/v1/connections/meta/assets",
        token,
        signal,
        schema: AssetsSchema,
      }),
    select: (
      selection: {
        readonly ad_account_id: string;
        readonly dataset_id: string;
      },
      token: string,
      signal?: AbortSignal,
    ) =>
      requestJson(fetcher, {
        path: "/api/v1/connections/meta/selection",
        method: "PUT",
        body: selection,
        token,
        signal,
        schema: SelectionSchema,
      }),
  };
}
export type ConnectionsApi = ReturnType<typeof makeConnectionsApi>;
