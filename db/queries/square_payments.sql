-- name: ReadSquarePayment :one
SELECT p.* FROM square_payments p JOIN provider_connections c ON c.id = p.connection_id
WHERE c.tenant_id = $1 AND c.provider = 'square' AND p.square_payment_id = $2;

-- name: ListSquarePayments :many
SELECT p.* FROM square_payments p JOIN provider_connections c ON c.id = p.connection_id
WHERE c.tenant_id = @tenant_id AND c.provider = 'square'
    AND (@eligibility::text = '' OR p.eligibility = @eligibility)
    AND (NOT @has_cursor::boolean OR (p.completed_at, p.square_payment_id) > (@after_time::timestamptz, @after_id::text))
ORDER BY p.completed_at, p.square_payment_id LIMIT @page_limit;

-- name: ListSquareRechecks :many
SELECT p.square_payment_id FROM square_payments p JOIN provider_connections c ON c.id = p.connection_id
WHERE c.tenant_id = $1 AND c.provider = 'square' AND p.eligibility IN ('pending', 'waiting_customer')
ORDER BY p.completed_at, p.square_payment_id;

-- name: SaveSquarePayment :one
INSERT INTO square_payments(connection_id, square_payment_id, square_location_id, provider_updated_at,
    amount_minor, currency, completed_at, eligibility, eligibility_reason)
SELECT c.id, @payment_id, @location_id, @provider_updated_at, @amount_minor, @currency,
    @completed_at, @eligibility, @eligibility_reason
FROM provider_connections c WHERE c.tenant_id = @tenant_id AND c.provider = 'square'
ON CONFLICT (connection_id, square_payment_id) DO UPDATE SET
    square_location_id = EXCLUDED.square_location_id, provider_updated_at = EXCLUDED.provider_updated_at,
    amount_minor = EXCLUDED.amount_minor, currency = EXCLUDED.currency,
    eligibility = EXCLUDED.eligibility, eligibility_reason = EXCLUDED.eligibility_reason
WHERE EXCLUDED.provider_updated_at >= square_payments.provider_updated_at
RETURNING *;
