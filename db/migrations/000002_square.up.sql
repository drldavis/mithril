CREATE TABLE square_oauth_attempts (
    state_hash bytea PRIMARY KEY CHECK (octet_length(state_hash) = 32),
    tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    expires_at timestamptz NOT NULL
);
CREATE INDEX square_oauth_expiry ON square_oauth_attempts(expires_at);

ALTER TABLE provider_connections
    ADD COLUMN square_payment_checkpoint_at timestamptz,
    ADD COLUMN square_last_synced_at timestamptz,
    ADD COLUMN square_tracking_started_at timestamptz,
    ADD COLUMN square_sync_failed boolean NOT NULL DEFAULT false,
    ADD COLUMN square_known_location_ids text[] NOT NULL DEFAULT '{}'
        CHECK (array_position(square_known_location_ids, NULL) IS NULL AND
               array_position(square_known_location_ids, '') IS NULL),
    ADD COLUMN square_merchant_name text;

CREATE TABLE square_payments (
    connection_id uuid NOT NULL REFERENCES provider_connections(id) ON DELETE RESTRICT,
    square_payment_id text NOT NULL CHECK (square_payment_id <> ''),
    square_location_id text NOT NULL CHECK (square_location_id <> ''),
    provider_updated_at timestamptz NOT NULL,
    amount_minor bigint NOT NULL,
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    completed_at timestamptz NOT NULL,
    eligibility text NOT NULL,
    eligibility_reason text,
    PRIMARY KEY (connection_id, square_payment_id),
    CHECK (
        (eligibility = 'eligible' AND eligibility_reason IS NULL) OR
        (eligibility = 'pending' AND eligibility_reason IS NOT NULL AND eligibility_reason = 'customer_lookup_pending') OR
        (eligibility IN ('waiting_customer', 'unmatched') AND eligibility_reason IS NOT NULL AND
            eligibility_reason IN ('customer_not_linked', 'no_usable_customer_identifier')) OR
        (eligibility = 'ignored' AND eligibility_reason IS NOT NULL AND
            eligibility_reason IN ('tracking_inactive', 'before_tracking_start', 'payment_not_completed'))
    )
);
CREATE INDEX square_payment_rechecks ON square_payments(connection_id, completed_at, square_payment_id)
    WHERE eligibility IN ('pending', 'waiting_customer');
