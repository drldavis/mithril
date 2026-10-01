export interface DateRange {
  readonly start_date: string;
  readonly end_date: string;
}
export function isCalendarDate(value: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T12:00:00Z`);
  return (
    Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value
  );
}
export function validRange(range: DateRange) {
  return (
    isCalendarDate(range.start_date) &&
    isCalendarDate(range.end_date) &&
    range.start_date <= range.end_date
  );
}
export function readRange(
  search: string,
):
  | { status: "missing" }
  | { status: "invalid" }
  | { status: "valid"; range: DateRange } {
  const params = new URLSearchParams(search);
  if (!params.has("start_date") && !params.has("end_date"))
    return { status: "missing" };
  const range = {
    start_date: params.get("start_date") ?? "",
    end_date: params.get("end_date") ?? "",
  };
  return validRange(range) ? { status: "valid", range } : { status: "invalid" };
}
export function offsetDate(value: string, days: number) {
  const date = new Date(`${value}T12:00:00Z`);
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}
export function last30Days(timezone: string, now = new Date()): DateRange {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: timezone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).formatToParts(now);
  const part = (type: string) =>
    parts.find((item) => item.type === type)!.value;
  const today = `${part("year")}-${part("month")}-${part("day")}`;
  return {
    start_date: offsetDate(today, -30),
    end_date: offsetDate(today, -1),
  };
}
export function rangeQuery(range: DateRange) {
  return new URLSearchParams({
    start_date: range.start_date,
    end_date: range.end_date,
  }).toString();
}
export function formatDate(value: string) {
  return new Intl.DateTimeFormat(undefined, {
    dateStyle: "medium",
    timeZone: "UTC",
  }).format(new Date(`${value}T12:00:00Z`));
}
