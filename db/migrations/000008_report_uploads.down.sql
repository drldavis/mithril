DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM report_imports) OR EXISTS(SELECT 1 FROM meta_lead_submissions WHERE connection_id IS NULL) OR EXISTS(SELECT 1 FROM meta_lead_form_daily_spend WHERE connection_id IS NULL) OR EXISTS(SELECT 1 FROM meta_lead_cohort_daily_results WHERE connection_id IS NULL) THEN
  RAISE EXCEPTION 'Cannot remove report uploads while uploaded facts or imports exist';
 END IF;
END $$;
ALTER TABLE meta_lead_cohort_daily_results DROP CONSTRAINT meta_lead_cohort_daily_results_pkey, DROP COLUMN reporting_account_id,
 ALTER COLUMN connection_id SET NOT NULL, ALTER COLUMN ad_account_id SET NOT NULL,
 ADD PRIMARY KEY(connection_id,ad_account_id,square_connection_id,square_merchant_id,cohort_date);
ALTER TABLE meta_lead_form_daily_spend DROP CONSTRAINT meta_lead_form_daily_spend_pkey, DROP COLUMN last_import_id, DROP COLUMN reporting_account_id,
 ALTER COLUMN connection_id SET NOT NULL, ALTER COLUMN ad_account_id SET NOT NULL, ALTER COLUMN form_id SET NOT NULL,
 ADD PRIMARY KEY(connection_id,ad_account_id,ad_id,report_date);
ALTER TABLE meta_lead_submissions DROP CONSTRAINT meta_lead_submissions_pkey, DROP COLUMN last_import_id, DROP COLUMN reporting_account_id, DROP COLUMN contact_format,
 ALTER COLUMN connection_id SET NOT NULL, ALTER COLUMN ad_account_id SET NOT NULL,
 ADD PRIMARY KEY(connection_id,ad_account_id,lead_id);
DROP TABLE report_imports;
DROP TABLE reporting_accounts;
