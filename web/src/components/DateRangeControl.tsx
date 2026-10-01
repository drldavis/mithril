import { useState } from "react";
import { formatDate, last30Days, validRange, type DateRange } from "../dates";
export function DateRangeControl({
  range,
  timezone,
  onApply,
}: {
  readonly range: DateRange | null;
  readonly timezone: string | null;
  readonly onApply: (range: DateRange) => void;
}) {
  const [editing, setEditing] = useState(range === null);
  const [start, setStart] = useState(range?.start_date ?? "");
  const [end, setEnd] = useState(range?.end_date ?? "");
  const [error, setError] = useState(false);
  const recent = timezone ? last30Days(timezone) : null;
  const isRecent =
    range?.start_date === recent?.start_date &&
    range?.end_date === recent?.end_date;
  return (
    <div className="date-control">
      <div className="date-summary">
        {range && (
          <span>
            {formatDate(range.start_date)} – {formatDate(range.end_date)}
          </span>
        )}
        <label className="sr-only" htmlFor="range-preset">
          Date range
        </label>
        <select
          id="range-preset"
          value={editing || !isRecent ? "custom" : "recent"}
          onChange={(event) => {
            setError(false);
            if (event.target.value === "recent" && recent) {
              setEditing(false);
              onApply(recent);
            } else setEditing(true);
          }}
        >
          <option value="recent" disabled={!timezone}>
            Last 30 days
          </option>
          <option value="custom">Custom range</option>
        </select>
        {!editing && !isRecent && (
          <button className="quiet-button" onClick={() => setEditing(true)}>
            Edit dates
          </button>
        )}
      </div>
      {editing && (
        <form
          className="date-editor"
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            const next = { start_date: start, end_date: end };
            if (!validRange(next)) {
              setError(true);
              return;
            }
            setEditing(false);
            setError(false);
            onApply(next);
          }}
        >
          <label>
            Start date
            <input
              type="date"
              value={start}
              aria-invalid={error}
              aria-describedby={error ? "date-error" : undefined}
              onChange={(event) => setStart(event.target.value)}
            />
          </label>
          <label>
            End date
            <input
              type="date"
              value={end}
              aria-invalid={error}
              aria-describedby={error ? "date-error" : undefined}
              onChange={(event) => setEnd(event.target.value)}
            />
          </label>
          <button type="submit">Apply</button>
          {range && (
            <button
              type="button"
              className="quiet-button"
              onClick={() => {
                setEditing(false);
                setStart(range.start_date);
                setEnd(range.end_date);
                setError(false);
              }}
            >
              Cancel
            </button>
          )}
          {error && (
            <p id="date-error" role="alert">
              Enter valid dates with the end on or after the start.
            </p>
          )}
        </form>
      )}
    </div>
  );
}
