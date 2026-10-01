-- name: CreateSquareAttempt :exec
INSERT INTO square_oauth_attempts(state_hash, tenant_id, expires_at) VALUES ($1, $2, $3);

-- name: ConsumeSquareAttempt :one
DELETE FROM square_oauth_attempts WHERE state_hash = $1 AND expires_at > $2 RETURNING tenant_id;

-- name: DeleteExpiredSquareAttempts :exec
DELETE FROM square_oauth_attempts WHERE expires_at <= $1;
