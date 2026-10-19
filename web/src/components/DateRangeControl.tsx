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
    <div
      data-date-control=""
      className="mt-[-4.3rem] mb-6 ml-auto w-fit max-w-full tablet:mt-0 tablet:ml-0 tablet:w-full dashboard:m-0 dashboard:w-auto dashboard:justify-self-end"
    >
      <form
        className="flex flex-wrap items-end gap-4 rounded-xl border border-line bg-surface-raised px-4 py-[0.65rem] mobile:items-stretch dashboard-short:py-2"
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
        <label className="grid min-w-0 gap-[0.4rem] mobile:w-full dashboard-short:gap-1">
          Start date
          <input
            className="w-full min-w-0 bg-surface-inset text-foreground dashboard-short:py-[0.55rem]"
            type="date"
            value={start}
            aria-invalid={error}
            aria-describedby={error ? "date-error" : undefined}
            onChange={(event) => setStart(event.target.value)}
          />
        </label>
        <label className="grid min-w-0 gap-[0.4rem] mobile:w-full dashboard-short:gap-1">
          End date
          <input
            className="w-full min-w-0 bg-surface-inset text-foreground dashboard-short:py-[0.55rem]"
            type="date"
            value={end}
            aria-invalid={error}
            aria-describedby={error ? "date-error" : undefined}
            onChange={(event) => setEnd(event.target.value)}
          />
        </label>
        <button className="dashboard-short:py-[0.55rem]" type="submit">
          Apply
        </button>
        {range && (
          <button
            type="button"
            className="border-line bg-transparent text-quiet [&:hover:not(:disabled):not([aria-disabled=true])]:bg-surface-hover dashboard-short:py-[0.55rem]"
            onClick={cancelEditing}
          >
            Cancel
          </button>
        )}
        {error && (
          <p
            className="m-0 w-full text-error-text"
            id="date-error"
            role="alert"
          >
            Enter valid dates with the end on or after the start.
          </p>
        )}
      </form>
    </div>
  );
}
