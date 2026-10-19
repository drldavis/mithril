-- name: CreateWaitlistSignup :exec
INSERT INTO waitlist_signups (email)
VALUES ($1)
ON CONFLICT (email) DO NOTHING;
