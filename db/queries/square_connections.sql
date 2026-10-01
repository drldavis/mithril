-- name: ReadSquareConnection :one
SELECT id, external_account_id, status, created_at, square_payment_checkpoint_at,
    square_last_synced_at, square_tracking_started_at, square_sync_failed,
    square_known_location_ids, square_merchant_name
FROM provider_connections WHERE tenant_id = $1 AND provider = 'square';

-- name: ReadProviderStatus :one
SELECT status FROM provider_connections WHERE tenant_id = $1 AND provider = $2;

-- name: ListSquareTenants :many
SELECT tenant_id FROM provider_connections WHERE provider = 'square' AND status = 'connected' ORDER BY tenant_id;

-- name: RecordSquareLocations :exec
UPDATE provider_connections SET square_known_location_ids = $2, square_sync_failed = true
WHERE tenant_id = $1 AND provider = 'square';

-- name: RecordSquareFailure :exec
UPDATE provider_connections SET square_sync_failed = true WHERE tenant_id = $1 AND provider = 'square';

-- name: FinishSquareSync :exec
UPDATE provider_connections SET square_payment_checkpoint_at = $2, square_last_synced_at = $3,
    square_sync_failed = false WHERE tenant_id = $1 AND provider = 'square';

-- name: UpdateSquareMerchantName :exec
UPDATE provider_connections SET square_merchant_name = $2 WHERE tenant_id = $1 AND provider = 'square';

-- name: ActivateSquareTracking :one
UPDATE provider_connections SET square_tracking_started_at = COALESCE(square_tracking_started_at, $2)
WHERE tenant_id = $1 AND provider = 'square' AND status = 'connected' RETURNING square_tracking_started_at;

-- name: ReauthorizeSquareConnection :exec
UPDATE provider_connections SET status = 'needs_reauthorization', square_sync_failed = true,
    updated_at = now() WHERE tenant_id = $1 AND provider = 'square';
