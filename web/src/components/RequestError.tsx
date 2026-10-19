import type { ApiFailure } from "../api/ApiError";
const messages: Record<ApiFailure["_tag"], string> = {
  PreviewChanged:
    "Your data changed since this review. Review the files again.",
  PreviewExpired: "This review expired. Review the files again.",
  IdempotencyConflict: "This upload changed. Review the files again.",
  UploadTooLarge: "Choose up to 10 files, totaling no more than 25 MB.",
  UnsupportedMediaType: "Upload the original CSV export from Meta.",
  Unauthenticated: "Your session has expired. Please sign in again.",
  Forbidden: "Your account does not have access to this business.",
  ServiceUnavailable: "We couldn't reach the service. Please try again.",
  ProviderUnavailable:
    "The provider is temporarily unavailable. Please try again.",
  UnexpectedResponse: "We couldn't load a valid response. Please try again.",
  InvalidRequest:
    "The request was not accepted. Check your selection and try again.",
  InvalidDateRange: "Choose a valid start and end date.",
  ConnectionNotReady:
    "Meta needs to be reconnected before you can choose assets.",
  AssetUnavailable:
    "A selected asset is no longer available. Reload the choices and select again.",
};
export function RequestError({
  error,
  onRetry,
  retryLabel = "Retry",
}: {
  readonly error: ApiFailure | null;
  readonly onRetry?: () => void;
  readonly retryLabel?: string;
}) {
  if (error === null) return null;
  return (
    <div
      className="mb-4 rounded-[0.65rem] border px-5 py-4 wrap-anywhere [&_p:last-child]:mb-0 border-error-border bg-error-surface"
      role="alert"
    >
      <p>{messages[error._tag]}</p>
      {onRetry && (
        <button type="button" onClick={onRetry}>
          {retryLabel}
        </button>
      )}
    </div>
  );
}
