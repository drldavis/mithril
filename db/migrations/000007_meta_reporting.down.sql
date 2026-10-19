DROP TABLE meta_lead_cohort_daily_results;
DROP TABLE meta_lead_form_daily_spend;
DROP TABLE meta_lead_submissions;
ALTER TABLE provider_connections
 DROP COLUMN meta_reporting_checkpoint,
 DROP COLUMN meta_reporting_last_complete_at,
 DROP COLUMN meta_reporting_last_attempt_at,
 DROP COLUMN meta_reporting_failure_reason,
 DROP COLUMN meta_reporting_failure_scope;
DROP INDEX square_reporting_merchant;
ALTER TABLE square_payments
 DROP CONSTRAINT reporting_payment_contact_complete,
 DROP COLUMN reporting_merchant_id,
 DROP COLUMN reporting_customer_id,
 DROP COLUMN reporting_gross_amount_minor,
 DROP COLUMN reporting_currency,
 DROP COLUMN reporting_created_at,
 DROP COLUMN reporting_captured_at,
 DROP COLUMN reporting_provider_updated_at,
 DROP COLUMN reporting_payment_status,
 DROP COLUMN reporting_timing_basis,
 DROP COLUMN reporting_contact_ciphertext,
 DROP COLUMN reporting_contact_nonce,
 DROP COLUMN reporting_contact_key_version,
 DROP COLUMN reporting_contact_checked_at;
DELETE FROM square_payments WHERE eligibility='reporting_only';
ALTER TABLE square_payments DROP CONSTRAINT square_payments_check;
ALTER TABLE square_payments ADD CONSTRAINT square_payments_check CHECK (
 (eligibility='eligible' AND eligibility_reason IS NULL) OR
 (eligibility='pending' AND eligibility_reason='customer_lookup_pending' AND eligibility_reason IS NOT NULL) OR
 (eligibility IN ('waiting_customer','unmatched') AND eligibility_reason IN ('customer_not_linked','no_usable_customer_identifier') AND eligibility_reason IS NOT NULL) OR
 (eligibility='ignored' AND eligibility_reason IN ('tracking_inactive','before_tracking_start','payment_not_completed') AND eligibility_reason IS NOT NULL)
);
