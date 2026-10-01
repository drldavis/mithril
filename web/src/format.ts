export function formatTimestamp(value: string | null, timezone = "UTC") {
  if (value === null) return "Not yet available";
  return (
    new Intl.DateTimeFormat(undefined, {
      dateStyle: "medium",
      timeStyle: "short",
      timeZone: timezone,
    }).format(new Date(value)) + ` (${timezone})`
  );
}

export function formatMoney(
  value: { readonly amount_minor: number; readonly currency: string } | null,
) {
  if (value === null) return "—";
  const formatter = new Intl.NumberFormat(undefined, {
    style: "currency",
    currency: value.currency,
  });
  const digits = formatter.resolvedOptions().maximumFractionDigits ?? 2;
  return formatter.format(value.amount_minor / 10 ** digits);
}
export function formatRatio(value: number, currency: string) {
  return new Intl.NumberFormat(undefined, {
    style: "currency",
    currency,
    minimumFractionDigits: 0,
    maximumFractionDigits: 2,
  }).format(value);
}
export function formatPercent(value: number | null) {
  return value === null
    ? "—"
    : `${new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 }).format(value)}%`;
}
