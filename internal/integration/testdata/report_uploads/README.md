# Meta report fixture provenance

`leads-center.csv` reproduces the English headers and timestamp format in a
user-provided Leads Center UTF-8 BOM/comma export reviewed on 2026-10-22. All
contacts and names are synthetic. The original file remains outside the repository.

`organic-leads.csv` reproduces the UTF-16 little-endian BOM/tab encoding and English
headers downloaded from the authorized test Page on 2026-10-10. All identifiers,
contact values and names below are synthetic replacements. It is not a populated
paid export. Original bytes remain outside the repository.

`daily-spend.csv` is a synthetic populated example based on the English headers
observed in the test account's empty UTF-8 comma export. Its daily detail and omitted
zero-spend dates remain assumptions awaiting comparison with a populated Ads Manager
export. The supplied review period, not detail min/max, defines uploaded coverage.
