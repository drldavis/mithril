-- Restore local databases that applied the earlier, unreleased 000005 draft.
ALTER TABLE provider_connections ADD COLUMN IF NOT EXISTS meta_setup_baseline_ids text[];

ALTER TABLE meta_oauth_attempts
    ADD COLUMN purpose text NOT NULL DEFAULT 'setup'
        CHECK (purpose IN ('setup', 'delivery'));

ALTER TABLE provider_connections
    ADD COLUMN meta_token_type text
        CHECK (meta_token_type IN ('USER', 'SYSTEM_USER')),
    ADD CONSTRAINT meta_token_type_provider CHECK (provider = 'meta' OR meta_token_type IS NULL);
