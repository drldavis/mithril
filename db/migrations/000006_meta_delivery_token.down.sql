ALTER TABLE provider_connections
    DROP CONSTRAINT meta_token_type_provider,
    DROP COLUMN meta_token_type;

ALTER TABLE meta_oauth_attempts
    DROP COLUMN purpose;
