CREATE TABLE tenants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    clerk_org_id text NOT NULL UNIQUE,
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    clerk_user_id text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX users_tenant_id_idx ON users (tenant_id);

CREATE TABLE provider_connections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    provider text NOT NULL CHECK (provider IN ('square', 'meta')),
    external_account_id text,
    status text NOT NULL CHECK (status IN ('connected', 'needs_reauthorization', 'disconnected')),
    credentials_ciphertext bytea,
    credentials_nonce bytea,
    encryption_key_version text,
    credentials_expires_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, provider),
    CHECK (
        (credentials_ciphertext IS NULL AND credentials_nonce IS NULL AND encryption_key_version IS NULL)
        OR
        (credentials_ciphertext IS NOT NULL AND credentials_nonce IS NOT NULL AND encryption_key_version IS NOT NULL)
    ),
    CHECK (
        status <> 'connected'
        OR
        (credentials_ciphertext IS NOT NULL AND credentials_nonce IS NOT NULL AND encryption_key_version IS NOT NULL)
    )
);
