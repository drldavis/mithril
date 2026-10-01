CREATE TABLE meta_oauth_attempts (
    tenant_id uuid PRIMARY KEY REFERENCES tenants(id) ON DELETE RESTRICT,
    state_hash bytea NOT NULL UNIQUE CHECK (octet_length(state_hash) = 32),
    browser_binding_hash bytea NOT NULL CHECK (octet_length(browser_binding_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
    consumed_at timestamptz,
    CHECK (consumed_at IS NULL OR (consumed_at >= created_at AND consumed_at < expires_at))
);

ALTER TABLE provider_connections
    ADD COLUMN credential_generation uuid NOT NULL DEFAULT gen_random_uuid(),
    ADD COLUMN meta_ad_account_id text,
    ADD COLUMN meta_ad_account_name text,
    ADD COLUMN meta_ad_account_currency text,
    ADD COLUMN meta_ad_account_timezone text,
    ADD COLUMN meta_dataset_id text,
    ADD COLUMN meta_dataset_name text,
    ADD CONSTRAINT meta_selection_complete CHECK (
        num_nonnulls(meta_ad_account_id, meta_ad_account_name, meta_ad_account_currency,
            meta_ad_account_timezone, meta_dataset_id, meta_dataset_name) IN (0, 6)
    ),
    ADD CONSTRAINT meta_selection_ids_nonempty CHECK (
        length(btrim(meta_ad_account_id)) > 0 AND length(btrim(meta_dataset_id)) > 0
    ),
    ADD CONSTRAINT meta_selection_provider CHECK (provider = 'meta' OR
        num_nonnulls(meta_ad_account_id, meta_ad_account_name, meta_ad_account_currency,
            meta_ad_account_timezone, meta_dataset_id, meta_dataset_name) = 0);
