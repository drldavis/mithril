-- name: SaveProviderConnection :exec
INSERT INTO provider_connections (
    tenant_id,
    provider,
    external_account_id,
    status,
    credentials_ciphertext,
    credentials_nonce,
    encryption_key_version,
    credentials_expires_at
)
VALUES ($1, $2, $3, 'connected', $4, $5, $6, $7)
ON CONFLICT (tenant_id, provider) DO UPDATE
SET external_account_id = EXCLUDED.external_account_id,
    status = 'connected',
    credentials_ciphertext = EXCLUDED.credentials_ciphertext,
    credentials_nonce = EXCLUDED.credentials_nonce,
    encryption_key_version = EXCLUDED.encryption_key_version,
    credentials_expires_at = EXCLUDED.credentials_expires_at,
    credential_generation = gen_random_uuid(),
    meta_ad_account_id = CASE WHEN provider_connections.provider = 'meta' AND provider_connections.external_account_id = EXCLUDED.external_account_id THEN provider_connections.meta_ad_account_id END,
    meta_ad_account_name = CASE WHEN provider_connections.provider = 'meta' AND provider_connections.external_account_id = EXCLUDED.external_account_id THEN provider_connections.meta_ad_account_name END,
    meta_ad_account_currency = CASE WHEN provider_connections.provider = 'meta' AND provider_connections.external_account_id = EXCLUDED.external_account_id THEN provider_connections.meta_ad_account_currency END,
    meta_ad_account_timezone = CASE WHEN provider_connections.provider = 'meta' AND provider_connections.external_account_id = EXCLUDED.external_account_id THEN provider_connections.meta_ad_account_timezone END,
    meta_dataset_id = CASE WHEN provider_connections.provider = 'meta' AND provider_connections.external_account_id = EXCLUDED.external_account_id THEN provider_connections.meta_dataset_id END,
    meta_dataset_name = CASE WHEN provider_connections.provider = 'meta' AND provider_connections.external_account_id = EXCLUDED.external_account_id THEN provider_connections.meta_dataset_name END,
    meta_setup_baseline_ids = CASE WHEN provider_connections.provider = 'meta' AND provider_connections.external_account_id = EXCLUDED.external_account_id THEN provider_connections.meta_setup_baseline_ids END,
    updated_at = now();

-- name: FindProviderConnection :one
SELECT
    external_account_id,
    credentials_ciphertext,
    credentials_nonce,
    encryption_key_version,
    credentials_expires_at,
    credential_generation
FROM provider_connections
WHERE tenant_id = $1
  AND provider = $2
  AND status = 'connected';

-- name: DisconnectProviderConnection :execrows
UPDATE provider_connections
SET status = 'disconnected',
    credentials_ciphertext = NULL,
    credentials_nonce = NULL,
    encryption_key_version = NULL,
    credentials_expires_at = NULL,
    credential_generation = gen_random_uuid(),
    meta_ad_account_id = NULL,
    meta_ad_account_name = NULL,
    meta_ad_account_currency = NULL,
    meta_ad_account_timezone = NULL,
    meta_dataset_id = NULL,
    meta_dataset_name = NULL,
    meta_setup_baseline_ids = NULL,
    updated_at = now()
WHERE tenant_id = $1
  AND provider = $2;
