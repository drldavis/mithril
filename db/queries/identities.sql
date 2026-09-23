-- name: FindIdentityByClerkUserID :one
SELECT
    users.id AS user_id,
    tenants.id AS tenant_id,
    tenants.clerk_org_id,
    tenants.name AS tenant_name
FROM users
JOIN tenants ON tenants.id = users.tenant_id
WHERE users.clerk_user_id = $1;

-- name: FindTenantByClerkOrgID :one
SELECT id, clerk_org_id, name
FROM tenants
WHERE clerk_org_id = $1;

-- name: ResolveTenant :one
INSERT INTO tenants (clerk_org_id, name)
VALUES ($1, $2)
ON CONFLICT (clerk_org_id) DO UPDATE
SET clerk_org_id = tenants.clerk_org_id
RETURNING id, clerk_org_id, name;

-- name: ResolveUser :one
INSERT INTO users (tenant_id, clerk_user_id)
VALUES ($1, $2)
ON CONFLICT (clerk_user_id) DO UPDATE
SET clerk_user_id = users.clerk_user_id
RETURNING id, tenant_id;
