import { useState } from "react";
import { validRange, type DateRange } from "../dates";
export function DateRangeControl({
  range,
  onApply,
}: {
  readonly range: DateRange | null;
  readonly onApply: (range: DateRange) => void;
}) {
  const [start, setStart] = useState(range?.start_date ?? "");
  const [end, setEnd] = useState(range?.end_date ?? "");
  const [error, setError] = useState(false);
  const cancelEditing = () => {
    setStart(range?.start_date ?? "");
    setEnd(range?.end_date ?? "");
    setError(false);
  };
  return (
    <div className="date-control">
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
            onClick={cancelEditing}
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
    </div>
  );
}
