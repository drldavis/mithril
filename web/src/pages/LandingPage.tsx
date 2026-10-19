import { useState, type FormEvent } from "react";

export function LandingPage() {
  const [status, setStatus] = useState<"idle" | "saving" | "success" | "error">(
    "idle",
  );
  const [error, setError] = useState("");

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (status === "saving") return;
    const form = event.currentTarget;
    const email = String(new FormData(form).get("email") ?? "").trim();
    setStatus("saving");
    try {
      const response = await fetch("/api/v1/waitlist", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email }),
      });
      if (response.status !== 204) {
        setError(
          response.status === 400
            ? "Please enter a valid email address."
            : "We couldn’t save your email. Please try again.",
        );
        setStatus("error");
        return;
      }
      form.reset();
      setStatus("success");
    } catch {
      setError("We couldn’t save your email. Please try again.");
      setStatus("error");
    }
  }

  return (
    <div className="landing-page flex min-h-dvh flex-col font-sans text-[14px] leading-normal text-landing-text scheme-light">
      <header className="mx-auto flex w-full max-w-[1024px] shrink-0 items-center gap-[10px] px-[34px] py-[26px] text-[22px] font-[650] tracking-[-0.055em] text-landing-primary max-[620px]:p-[22px]">
        <span
          aria-hidden="true"
          className="inline-grid size-[29px] place-items-center rounded-full bg-landing-primary text-[21px] tracking-normal text-white"
        >
          ↻
        </span>
        <span>Flywheel</span>
      </header>
      <main className="mx-auto my-auto w-full max-w-[880px] shrink-0 px-8 py-11 text-center max-[620px]:px-5 max-[620px]:py-[30px]">
        <h1 className="mx-auto mb-0 max-w-[740px] text-[clamp(32px,5.2vw,51px)] leading-[1.09] font-semibold tracking-[-0.045em] text-balance">
          Which leads became customers?
          <br />
          How much did they spend?
        </h1>
        <p className="mx-auto mt-[21px] mb-0 max-w-[570px] text-[16px] leading-[1.65] text-pretty text-landing-muted max-[620px]:text-[15px]">
          Upload your Meta data and connect Square.
          <br />
          Flywheel shows who became a new paying customer
          <br className="max-[620px]:hidden" /> and how much they’ve paid.
        </p>
        <section
          aria-label="Example lead outcomes"
          className="landing-glass-card mt-[34px] mb-10 rounded-[20px] border text-left max-[620px]:mt-[27px]"
        >
          <div className="flex flex-wrap justify-between gap-3 border-b border-landing-border/20 px-[23px] py-[17px] text-[12px] text-landing-muted max-[620px]:px-5 max-[620px]:py-[14px]">
            <strong className="font-medium text-landing-text">
              Leads submitted July–September
            </strong>
            <span>Example data</span>
          </div>
          <dl className="grid grid-cols-[1.15fr_1fr_1fr] py-[27px] max-[620px]:grid-cols-1 max-[620px]:py-0">
            {[
              {
                label: "New customers",
                value: "34",
                detail: "of 120 leads",
                note: "Converted so far",
              },
              {
                label: "Meta ad spend",
                value: "$2,400",
                note: "July–September",
              },
              {
                label: "Revenue collected",
                value: "$8,160",
                note: "Collected through October 19",
                primary: true,
              },
            ].map((metric) => (
              <div
                key={metric.label}
                className="px-[23px] not-first:border-l not-first:border-landing-border/20 max-[620px]:grid max-[620px]:grid-cols-[1fr_auto] max-[620px]:items-center max-[620px]:gap-x-3 max-[620px]:gap-y-[7px] max-[620px]:p-5 max-[620px]:not-first:border-t max-[620px]:not-first:border-l-0 max-[350px]:grid-cols-1"
              >
                <dt className="mb-3 text-[13px] text-landing-muted max-[620px]:mb-0">
                  {metric.label}
                </dt>
                <dd
                  className={`m-0 text-[clamp(30px,4vw,40px)] leading-[1.1] font-[550] tracking-[-0.045em] whitespace-nowrap max-[620px]:text-[30px] ${metric.primary ? "text-landing-primary" : ""}`}
                >
                  {metric.value}
                  {metric.detail && (
                    <>
                      {" "}
                      <small className="text-[16px] font-normal tracking-[-0.025em] text-landing-muted max-[620px]:text-[14px]">
                        {metric.detail}
                      </small>
                    </>
                  )}
                </dd>
                <p className="mt-[13px] mb-0 text-[11px] text-landing-muted max-[620px]:col-span-full max-[620px]:mt-0">
                  {metric.note}
                </p>
              </div>
            ))}
          </dl>
        </section>
        <form
          className="mx-auto max-w-[520px] text-left"
          onSubmit={handleSubmit}
          onChange={() => {
            if (status !== "saving") setStatus("idle");
          }}
        >
          <h2 className="mb-4 text-center text-[24px] font-semibold text-landing-text">
            Get notified when Flywheel launches.
          </h2>
          <label htmlFor="signup-email" className="mb-[7px] block text-[12px]">
            Email address
          </label>
          <div className="flex items-stretch gap-[9px] max-[520px]:flex-col">
            <input
              id="signup-email"
              name="email"
              type="email"
              autoComplete="email"
              placeholder="you@company.com"
              required
              maxLength={254}
              disabled={status === "saving"}
              aria-describedby="signup-note"
              className="landing-glass-input min-w-0 flex-1 rounded-xl border-landing-border/30 bg-white/35 px-[14px] py-3 text-[16px] leading-[1.4] text-landing-text placeholder:text-landing-muted focus:border-landing-primary focus-visible:outline-landing-primary"
            />
            <button
              type="submit"
              disabled={status === "saving"}
              className="landing-submit-button min-h-[46px] shrink-0 rounded-xl border-0 bg-landing-primary px-5 py-[13px] text-[14px] leading-[1.4] font-[550] text-white hover:bg-landing-primary-hover focus-visible:outline-landing-primary"
            >
              {status === "saving"
                ? "Saving…"
                : status === "success"
                  ? "You’re on the list!"
                  : "Notify me at launch"}
            </button>
          </div>
          <p
            id="signup-note"
            className="mt-[10px] mb-0 text-center text-[12px] text-landing-muted"
          >
            We’ll email you when Flywheel launches.
          </p>
          <p
            role="status"
            className="mt-3 mb-0 text-center text-[13px] text-landing-muted"
          >
            {status === "success"
              ? "You’re on the list! We’ll email you when Flywheel launches."
              : status === "error"
                ? error
                : ""}
          </p>
          <noscript>
            <p className="text-center text-landing-muted">
              Please enable JavaScript to join the waitlist.
            </p>
          </noscript>
        </form>
      </main>
      <footer className="flex shrink-0 flex-wrap justify-between gap-[14px] border-t border-landing-border px-[34px] py-4 text-[11px] text-landing-muted max-[620px]:px-[22px] max-[620px]:py-[15px]">
        <span>Flywheel</span>
        <span>From lead to paying customer.</span>
      </footer>
    </div>
  );
}
