-- name: ReportingTenants :many
SELECT tenant_id FROM provider_connections WHERE provider='meta' AND meta_ad_account_id IS NOT NULL ORDER BY tenant_id;

-- name: ReadReportingLeads :many
SELECT l.* FROM meta_lead_submissions l JOIN provider_connections c ON c.id=l.connection_id
WHERE c.tenant_id=$1 AND c.provider='meta' AND l.ad_account_id=$2 ORDER BY l.lead_id LIMIT 100001;

-- name: ReadReportingPayments :many
SELECT p.amount_minor,p.square_payment_id,p.square_location_id,p.reporting_customer_id,p.reporting_gross_amount_minor,
 p.reporting_currency,p.reporting_created_at,p.reporting_captured_at,p.reporting_provider_updated_at,
 p.reporting_payment_status,p.reporting_timing_basis,p.reporting_contact_ciphertext,
 p.reporting_contact_nonce,p.reporting_contact_key_version,p.reporting_contact_checked_at
FROM square_payments p JOIN provider_connections c ON c.id=p.connection_id
WHERE c.tenant_id=$1 AND c.provider='square' AND p.reporting_merchant_id=$2
ORDER BY p.square_payment_id LIMIT 100001;

-- name: ReadReportingSpend :many
SELECT d.* FROM meta_lead_form_daily_spend d JOIN provider_connections c ON c.id=d.connection_id
WHERE c.tenant_id=$1 AND c.provider='meta' AND d.ad_account_id=$2 ORDER BY d.report_date,d.ad_id;

-- name: ReadReportingResults :many
SELECT r.* FROM meta_lead_cohort_daily_results r JOIN provider_connections c ON c.id=r.connection_id
WHERE c.tenant_id=$1 AND c.provider='meta' AND r.ad_account_id=$2
 AND r.square_connection_id=$3 AND r.square_merchant_id=$4 ORDER BY r.cohort_date;
