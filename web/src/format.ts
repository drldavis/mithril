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
