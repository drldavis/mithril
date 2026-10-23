import type { ImportKind } from "../api/reportingSchemas";
export function ExportInstructions({ kind }: { readonly kind: ImportKind }) {
  return (
    <details className="export-instructions">
      <summary>
        How to export {kind === "leads" ? "Facebook leads" : "ad spend"}
      </summary>
      {kind === "leads" && (
        <p>
          Upload an English CSV from Leads Center or Instant Forms. Leads Center
          exports use the Source column to identify paid leads and the ad
          account timezone you select for their dates. Only paid leads are
          included.
        </p>
      )}
      {kind === "leads" ? (
        <>
          <p>
            Already have a Leads Center CSV? Upload it below. To download an
            Instant Forms CSV:
          </p>
          <ol>
            <li>
              Open the{" "}
              <a
                href="https://business.facebook.com/latest/instant_forms/forms"
                target="_blank"
                rel="noopener noreferrer"
              >
                Instant Forms library (opens in a new tab)
              </a>
              . If prompted, select the Facebook Page used by your ads.
            </li>
            <li>
              To find it from Meta Business Suite, open the ☰ menu or All
              tools, then look for Instant Forms under Advertise. It may not
              appear in the main sidebar on Meta’s advertising home screen.
            </li>
            <li>Choose a form used by your Facebook or Instagram ads.</li>
            <li>
              Choose Download, then Download by date range. Select your
              reporting period and download the CSV.
            </li>
            <li>
              Repeat for every relevant form. Keep the original files and upload
              them together below.
            </li>
          </ol>
        </>
      ) : (
        <ol>
          <li>
            In Ads Manager, choose the correct ad account, open Ads, and select
            All ads.
          </li>
          <li>
            Filter Conversion location to Instant forms. Include all intended
            lead-form ads, even ads with no leads. Do not filter to active ads
            or Results greater than zero.
          </li>
          <li>Select the reporting period, then choose Breakdown → Day.</li>
          <li>
            Under Columns → Customize columns → Ad settings, include Account ID
            and Ad ID. Keep Amount spent. Choose Save a copy to apply.
          </li>
          <li>
            Open Export → Customize export, choose CSV, and check Include
            summary totals and Include deleted ads that contain delivery data.
          </li>
        </ol>
      )}
      <p>
        Use the original English CSV exports. Enter the same inclusive dates you
        selected when exporting, and the timezone shown in your ad account
        settings.
      </p>
      {kind === "leads" ? (
        <p>
          Instant Forms downloads are limited to the last 90 days. Flywheel
          cannot reconstruct older leads you did not save.
        </p>
      ) : (
        <p>
          The CSV does not identify the Instant forms filter. Check that filter
          before downloading. Dates with no detail rows contribute no additional
          spend within the period you confirm. Later uploads update matching
          ad/day rows; omitted rows do not erase earlier spend.
        </p>
      )}
    </details>
  );
}
