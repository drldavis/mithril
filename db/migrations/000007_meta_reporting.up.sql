ALTER TABLE square_payments DROP CONSTRAINT square_payments_check;
ALTER TABLE square_payments ADD CONSTRAINT square_payments_check CHECK (
 (eligibility IN ('eligible','reporting_only') AND eligibility_reason IS NULL) OR
 (eligibility='pending' AND eligibility_reason='customer_lookup_pending' AND eligibility_reason IS NOT NULL) OR
 (eligibility IN ('waiting_customer','unmatched') AND eligibility_reason IN ('customer_not_linked','no_usable_customer_identifier') AND eligibility_reason IS NOT NULL) OR
 (eligibility='ignored' AND eligibility_reason IN ('tracking_inactive','before_tracking_start','payment_not_completed') AND eligibility_reason IS NOT NULL)
);
ALTER TABLE square_payments
 ADD COLUMN reporting_merchant_id text CHECK(reporting_merchant_id<>''),
 ADD COLUMN reporting_customer_id text CHECK(reporting_customer_id<>''),
 ADD COLUMN reporting_gross_amount_minor bigint CHECK(reporting_gross_amount_minor>=0),
 ADD COLUMN reporting_currency text CHECK(reporting_currency ~ '^[A-Z]{3}$'),
 ADD COLUMN reporting_created_at timestamptz,
 ADD COLUMN reporting_captured_at timestamptz,
 ADD COLUMN reporting_provider_updated_at timestamptz,
 ADD COLUMN reporting_payment_status text,
 ADD COLUMN reporting_timing_basis text CHECK(reporting_timing_basis IN ('card_capture','created_updated','unknown')),
 ADD COLUMN reporting_contact_ciphertext bytea,
 ADD COLUMN reporting_contact_nonce bytea,
 ADD COLUMN reporting_contact_key_version text,
 ADD COLUMN reporting_contact_checked_at timestamptz,
 ADD CONSTRAINT reporting_payment_contact_complete CHECK(num_nonnulls(reporting_contact_ciphertext,reporting_contact_nonce,reporting_contact_key_version) IN (0,3));
CREATE INDEX square_reporting_merchant ON square_payments(connection_id,reporting_merchant_id,square_payment_id);

CREATE TABLE meta_lead_submissions (
 connection_id uuid NOT NULL REFERENCES provider_connections(id),
 ad_account_id text NOT NULL CHECK(ad_account_id<>''),
 lead_id text NOT NULL CHECK(lead_id<>''),
 form_id text, ad_id text,
 submitted_at timestamptz NOT NULL,
 source_status text NOT NULL CHECK(source_status IN ('paid_form','organic','test','unknown')),
 contact_ciphertext bytea, contact_nonce bytea, contact_key_version text,
 observed_at timestamptz NOT NULL,
 PRIMARY KEY(connection_id,ad_account_id,lead_id),
 CHECK(source_status<>'paid_form' OR (form_id IS NOT NULL AND form_id<>'' AND ad_id IS NOT NULL AND ad_id<>'')),
 CHECK(num_nonnulls(contact_ciphertext,contact_nonce,contact_key_version) IN (0,3))
);
CREATE INDEX meta_lead_dates ON meta_lead_submissions(connection_id,ad_account_id,submitted_at,lead_id);
CREATE TABLE meta_lead_form_daily_spend (
 connection_id uuid NOT NULL REFERENCES provider_connections(id),
 ad_account_id text NOT NULL CHECK(ad_account_id<>''),
 ad_id text NOT NULL CHECK(ad_id<>''), form_id text NOT NULL CHECK(form_id<>''),
 report_date date NOT NULL, amount_minor bigint NOT NULL CHECK(amount_minor>=0),
 currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'), observed_at timestamptz NOT NULL,
 PRIMARY KEY(connection_id,ad_account_id,ad_id,report_date)
);
CREATE TABLE meta_lead_cohort_daily_results (
 connection_id uuid NOT NULL REFERENCES provider_connections(id),
 ad_account_id text NOT NULL CHECK(ad_account_id<>''),
 square_connection_id uuid NOT NULL REFERENCES provider_connections(id),
 square_merchant_id text NOT NULL CHECK(square_merchant_id<>''),
 cohort_date date NOT NULL,
 verified_lead_count bigint NOT NULL CHECK(verified_lead_count>=0),
 converted_lead_count bigint NOT NULL CHECK(converted_lead_count>=0 AND converted_lead_count<=verified_lead_count),
 unverified_submission_counts jsonb NOT NULL CHECK(jsonb_typeof(unverified_submission_counts)='object'),
 matched_revenue_minor bigint CHECK(matched_revenue_minor>=0),
 currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),
 revenue_unavailable_reason text CHECK(revenue_unavailable_reason='mixed_currency'),
 PRIMARY KEY(connection_id,ad_account_id,square_connection_id,square_merchant_id,cohort_date),
 CHECK((matched_revenue_minor IS NOT NULL AND revenue_unavailable_reason IS NULL) OR
       (matched_revenue_minor IS NULL AND revenue_unavailable_reason IS NOT NULL))
);
ALTER TABLE provider_connections
 ADD COLUMN meta_reporting_checkpoint jsonb,
 ADD COLUMN meta_reporting_last_complete_at timestamptz,
 ADD COLUMN meta_reporting_last_attempt_at timestamptz,
 ADD COLUMN meta_reporting_failure_reason text,
 ADD COLUMN meta_reporting_failure_scope jsonb;
