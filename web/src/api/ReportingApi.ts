import { requestJson, type Fetch } from "./http";
import {
  AcceptedSchema,
  ImportSchema,
  PreviewSchema,
  SourcesSchema,
  type ImportKind,
} from "./reportingSchemas";
export interface UploadMetadata {
  readonly timezone?: string;
  readonly files: readonly {
    readonly file_index: number;
    readonly start_date: string;
    readonly end_date: string;
  }[];
}
function uploadForm(files: readonly File[]) {
  const form = new FormData();
  files.forEach((file) => form.append("files", file));
  return form;
}
export function makeReportingApi(fetcher: Fetch = fetch) {
  return {
    sources: (token: string, signal?: AbortSignal) =>
      requestJson(fetcher, {
        path: "/api/v1/reporting/sources",
        token,
        signal,
        schema: SourcesSchema,
      }),
    preview: (
      kind: ImportKind,
      files: readonly File[],
      metadata: UploadMetadata,
      token: string,
      signal?: AbortSignal,
    ) => {
      const form = uploadForm(files);
      form.append("kind", kind);
      form.append("metadata", JSON.stringify(metadata));
      return requestJson(fetcher, {
        path: "/api/v1/reporting/imports/preview",
        method: "POST",
        form,
        token,
        signal,
        schema: PreviewSchema,
      });
    },
    accept: (
      files: readonly File[],
      previewToken: string,
      key: string,
      token: string,
      signal?: AbortSignal,
    ) => {
      const form = uploadForm(files);
      form.append("preview_token", previewToken);
      return requestJson(fetcher, {
        path: "/api/v1/reporting/imports",
        method: "POST",
        form,
        headers: { "Idempotency-Key": key },
        token,
        signal,
        schema: AcceptedSchema,
        successStatus: 202,
      });
    },
    get: (id: string, token: string, signal?: AbortSignal) =>
      requestJson(fetcher, {
        path: `/api/v1/reporting/imports/${encodeURIComponent(id)}`,
        token,
        signal,
        schema: ImportSchema,
      }),
  };
}
export type ReportingApi = ReturnType<typeof makeReportingApi>;
