CREATE TABLE reporting_accounts (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 tenant_id uuid NOT NULL REFERENCES tenants(id),
 source_kind text NOT NULL CHECK(source_kind IN ('upload','meta_api')),
 meta_ad_account_id text CHECK(meta_ad_account_id<>''),
 legacy_meta_connection_id uuid REFERENCES provider_connections(id),
 timezone text CHECK(timezone<>''), currency text CHECK(currency ~ '^[A-Z]{3}$'),
 source_revision bigint NOT NULL DEFAULT 0 CHECK(source_revision>=0),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 square_checkpoint jsonb, square_last_attempt_at timestamptz, square_last_complete_at timestamptz,
 square_failure jsonb, published_report jsonb, report_failure jsonb,
 UNIQUE(tenant_id,id),
 CHECK(source_kind<>'upload' OR (currency IS NOT NULL AND currency='USD' AND legacy_meta_connection_id IS NULL)),
 CHECK(source_kind<>'meta_api' OR (legacy_meta_connection_id IS NOT NULL AND meta_ad_account_id IS NOT NULL))
);
CREATE UNIQUE INDEX reporting_upload_tenant ON reporting_accounts(tenant_id) WHERE source_kind='upload';
CREATE UNIQUE INDEX reporting_legacy_account ON reporting_accounts(legacy_meta_connection_id,meta_ad_account_id) WHERE source_kind='meta_api';

CREATE TABLE report_imports (
 id uuid PRIMARY KEY, tenant_id uuid NOT NULL, reporting_account_id uuid NOT NULL,
 kind text NOT NULL CHECK(kind IN ('leads','spend')),
 idempotency_key uuid NOT NULL, request_digest bytea NOT NULL CHECK(octet_length(request_digest)=32),
 preview_revision bigint NOT NULL CHECK(preview_revision>=0), parser_version integer NOT NULL CHECK(parser_version>0),
 status text NOT NULL CHECK(status IN ('queued','processing','succeeded','failed')),
 submitted_at timestamptz NOT NULL, completed_at timestamptz,
 files jsonb NOT NULL CHECK(jsonb_typeof(files)='array' AND jsonb_array_length(files) BETWEEN 1 AND 10),
 summary jsonb NOT NULL CHECK(jsonb_typeof(summary)='object'),
 payload_ciphertext bytea, payload_nonce bytea, payload_key_version text,
 failure_code text CHECK(failure_code IN ('import_failed','source_changed')), applied_revision bigint CHECK(applied_revision>0),
 UNIQUE(tenant_id,idempotency_key), UNIQUE(reporting_account_id,id),
 FOREIGN KEY(tenant_id,reporting_account_id) REFERENCES reporting_accounts(tenant_id,id),
 CHECK((status IN ('queued','processing') AND completed_at IS NULL AND failure_code IS NULL AND applied_revision IS NULL AND num_nonnulls(payload_ciphertext,payload_nonce,payload_key_version)=3)
 OR (status='succeeded' AND completed_at IS NOT NULL AND failure_code IS NULL AND applied_revision IS NOT NULL AND num_nonnulls(payload_ciphertext,payload_nonce,payload_key_version)=0)
 OR (status='failed' AND completed_at IS NOT NULL AND failure_code IS NOT NULL AND applied_revision IS NULL AND num_nonnulls(payload_ciphertext,payload_nonce,payload_key_version)=0))
);
CREATE INDEX report_import_latest ON report_imports(reporting_account_id,kind,submitted_at DESC,id);
CREATE INDEX report_import_pending ON report_imports(submitted_at,id) WHERE status IN ('queued','processing');

INSERT INTO reporting_accounts(tenant_id,source_kind,legacy_meta_connection_id,meta_ad_account_id,timezone,currency,square_checkpoint,square_last_attempt_at,square_last_complete_at)
SELECT c.tenant_id,'meta_api',c.id,contexts.account,
 CASE WHEN c.meta_ad_account_id=contexts.account THEN c.meta_ad_account_timezone WHEN c.meta_reporting_checkpoint->'Scope'->>'AccountID'=contexts.account THEN c.meta_reporting_checkpoint->'Scope'->>'Timezone' END,
 CASE WHEN c.meta_ad_account_id=contexts.account THEN c.meta_ad_account_currency WHEN c.meta_reporting_checkpoint->'Scope'->>'AccountID'=contexts.account THEN c.meta_reporting_checkpoint->'Scope'->>'Currency' END,
 CASE WHEN c.meta_reporting_checkpoint->'Scope'->>'AccountID'=contexts.account THEN c.meta_reporting_checkpoint END,
 c.meta_reporting_last_attempt_at,c.meta_reporting_last_complete_at
FROM (
 SELECT connection_id,ad_account_id account FROM meta_lead_submissions
 UNION SELECT connection_id,ad_account_id FROM meta_lead_form_daily_spend
 UNION SELECT connection_id,ad_account_id FROM meta_lead_cohort_daily_results
 UNION SELECT id,meta_ad_account_id FROM provider_connections WHERE provider='meta' AND meta_ad_account_id IS NOT NULL
 UNION SELECT id,meta_reporting_checkpoint->'Scope'->>'AccountID' FROM provider_connections WHERE provider='meta' AND meta_reporting_checkpoint->'Scope'->>'AccountID' IS NOT NULL
) contexts JOIN provider_connections c ON c.id=contexts.connection_id;

ALTER TABLE meta_lead_submissions ADD COLUMN reporting_account_id uuid REFERENCES reporting_accounts(id), ADD COLUMN last_import_id uuid,
 ADD COLUMN contact_format text NOT NULL DEFAULT 'legacy_v1' CHECK(contact_format IN ('legacy_v1','upload_v1'));
UPDATE meta_lead_submissions l SET reporting_account_id=a.id FROM reporting_accounts a WHERE a.legacy_meta_connection_id=l.connection_id AND a.meta_ad_account_id=l.ad_account_id;
ALTER TABLE meta_lead_submissions DROP CONSTRAINT meta_lead_submissions_pkey;
ALTER TABLE meta_lead_submissions ALTER COLUMN reporting_account_id SET NOT NULL, ALTER COLUMN connection_id DROP NOT NULL, ALTER COLUMN ad_account_id DROP NOT NULL,
 ADD PRIMARY KEY(reporting_account_id,lead_id),
 ADD FOREIGN KEY(reporting_account_id,last_import_id) REFERENCES report_imports(reporting_account_id,id),
 ADD CHECK(contact_format<>'legacy_v1' OR (connection_id IS NOT NULL AND ad_account_id IS NOT NULL));
CREATE INDEX uploaded_lead_dates ON meta_lead_submissions(reporting_account_id,submitted_at,lead_id);

ALTER TABLE meta_lead_form_daily_spend ADD COLUMN reporting_account_id uuid REFERENCES reporting_accounts(id), ADD COLUMN last_import_id uuid;
UPDATE meta_lead_form_daily_spend l SET reporting_account_id=a.id FROM reporting_accounts a WHERE a.legacy_meta_connection_id=l.connection_id AND a.meta_ad_account_id=l.ad_account_id;
ALTER TABLE meta_lead_form_daily_spend DROP CONSTRAINT meta_lead_form_daily_spend_pkey;
ALTER TABLE meta_lead_form_daily_spend ALTER COLUMN reporting_account_id SET NOT NULL, ALTER COLUMN connection_id DROP NOT NULL, ALTER COLUMN ad_account_id DROP NOT NULL, ALTER COLUMN form_id DROP NOT NULL,
 ADD PRIMARY KEY(reporting_account_id,ad_id,report_date),
 ADD FOREIGN KEY(reporting_account_id,last_import_id) REFERENCES report_imports(reporting_account_id,id);
CREATE INDEX uploaded_spend_dates ON meta_lead_form_daily_spend(reporting_account_id,report_date,ad_id);

ALTER TABLE meta_lead_cohort_daily_results ADD COLUMN reporting_account_id uuid REFERENCES reporting_accounts(id);
UPDATE meta_lead_cohort_daily_results l SET reporting_account_id=a.id FROM reporting_accounts a WHERE a.legacy_meta_connection_id=l.connection_id AND a.meta_ad_account_id=l.ad_account_id;
ALTER TABLE meta_lead_cohort_daily_results DROP CONSTRAINT meta_lead_cohort_daily_results_pkey;
ALTER TABLE meta_lead_cohort_daily_results ALTER COLUMN reporting_account_id SET NOT NULL, ALTER COLUMN connection_id DROP NOT NULL, ALTER COLUMN ad_account_id DROP NOT NULL,
 ADD PRIMARY KEY(reporting_account_id,square_connection_id,square_merchant_id,cohort_date);
