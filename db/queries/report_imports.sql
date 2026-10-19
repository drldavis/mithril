-- name: PendingReportImportTenants :many
SELECT DISTINCT tenant_id FROM report_imports WHERE status IN ('queued','processing') ORDER BY tenant_id;

-- name: UploadedReportingTenants :many
SELECT tenant_id FROM reporting_accounts WHERE source_kind='upload' ORDER BY tenant_id;
