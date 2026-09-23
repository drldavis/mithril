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
    updated_at = now();

-- name: FindProviderConnection :one
SELECT
    external_account_id,
    credentials_ciphertext,
    credentials_nonce,
    encryption_key_version,
    credentials_expires_at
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
    updated_at = now()
WHERE tenant_id = $1
  AND provider = $2;
