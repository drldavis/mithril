-- name: ReplaceMetaOAuthAttempt :exec
INSERT INTO meta_oauth_attempts (tenant_id, state_hash, browser_binding_hash, created_at, expires_at, purpose)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id) DO UPDATE SET state_hash = EXCLUDED.state_hash,
    browser_binding_hash = EXCLUDED.browser_binding_hash, created_at = EXCLUDED.created_at,
    expires_at = EXCLUDED.expires_at, purpose = EXCLUDED.purpose, consumed_at = NULL;

-- name: ClaimMetaOAuthAttempt :one
UPDATE meta_oauth_attempts SET consumed_at = sqlc.arg(at_time)
WHERE state_hash = $1 AND browser_binding_hash = $2 AND consumed_at IS NULL
    AND created_at <= sqlc.arg(at_time) AND expires_at > sqlc.arg(at_time)
RETURNING tenant_id, purpose;

-- name: LockMetaOAuthAttempt :one
SELECT tenant_id FROM meta_oauth_attempts
WHERE tenant_id = $1 AND state_hash = $2 AND consumed_at IS NOT NULL
    AND expires_at > sqlc.arg(at_time)
FOR UPDATE;

-- name: ListConnectionMetadata :many
SELECT provider, status, credentials_expires_at, credential_generation, meta_token_type,
    meta_ad_account_id, meta_ad_account_name, meta_ad_account_currency,
    meta_ad_account_timezone, meta_dataset_id, meta_dataset_name
FROM provider_connections WHERE tenant_id = $1 ORDER BY provider;

-- name: GetMetaDeliveryTarget :one
SELECT credential_generation, external_account_id, meta_ad_account_id, meta_dataset_id
FROM provider_connections
WHERE tenant_id = $1 AND provider = 'meta' AND status IN ('connected', 'needs_reauthorization')
    AND external_account_id IS NOT NULL AND meta_ad_account_id IS NOT NULL
    AND meta_dataset_id IS NOT NULL;

-- name: LockMetaDeliveryTarget :one
SELECT credential_generation, external_account_id, meta_ad_account_id, meta_dataset_id
FROM provider_connections
WHERE tenant_id = $1 AND provider = 'meta' AND status IN ('connected', 'needs_reauthorization')
    AND external_account_id IS NOT NULL AND meta_ad_account_id IS NOT NULL
    AND meta_dataset_id IS NOT NULL
FOR UPDATE;

-- name: CompleteMetaDatasetSetup :execrows
UPDATE provider_connections SET external_account_id = sqlc.arg(external_account_id),
    meta_ad_account_id = $3, meta_ad_account_name = $4,
    meta_ad_account_currency = $5, meta_ad_account_timezone = $6,
    meta_dataset_id = $7, meta_dataset_name = 'Flywheel Purchases', updated_at = now()
WHERE tenant_id = $1 AND provider = 'meta' AND credential_generation = $2
    AND status = 'connected' AND meta_dataset_id IS NULL
    AND (credentials_expires_at IS NULL OR credentials_expires_at > sqlc.arg(at_time));

-- name: ChangeMetaAdAccount :execrows
UPDATE provider_connections SET meta_ad_account_id = $3, meta_ad_account_name = $4,
    meta_ad_account_currency = $5, meta_ad_account_timezone = $6, updated_at = now()
WHERE tenant_id = $1 AND provider = 'meta' AND credential_generation = $2
    AND status = 'connected' AND meta_dataset_id IS NOT NULL
    AND external_account_id = sqlc.arg(business_id)
    AND (credentials_expires_at IS NULL OR credentials_expires_at > sqlc.arg(at_time));

-- name: GetMetaSetup :one
SELECT external_account_id, meta_ad_account_id, meta_dataset_id
FROM provider_connections WHERE tenant_id = $1 AND provider = 'meta' AND credential_generation = $2
    AND status = 'connected' AND (credentials_expires_at IS NULL OR credentials_expires_at > sqlc.arg(at_time));

-- name: InvalidateMetaConnection :execrows
UPDATE provider_connections SET status = 'needs_reauthorization', updated_at = now()
WHERE tenant_id = $1 AND provider = 'meta' AND credential_generation = $2 AND status = 'connected';

-- name: UpdateMetaExpiry :execrows
UPDATE provider_connections SET credentials_expires_at = CASE
    WHEN credentials_expires_at IS NULL THEN sqlc.narg(expires_at)::timestamptz
    WHEN sqlc.narg(expires_at)::timestamptz IS NULL THEN credentials_expires_at
    ELSE LEAST(credentials_expires_at, sqlc.narg(expires_at)::timestamptz) END,
    updated_at = now()
WHERE tenant_id = $1 AND provider = 'meta' AND credential_generation = $2 AND status = 'connected';

-- name: CheckMetaGeneration :one
SELECT credential_generation, credentials_expires_at FROM provider_connections
WHERE tenant_id = $1 AND provider = 'meta' AND credential_generation = $2
    AND status = 'connected'
    AND (credentials_expires_at IS NULL OR credentials_expires_at > sqlc.arg(at_time));
