package service

import (
	"context"
	"errors"
	"strings"

	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

type requestIdentityContextKey struct{}

type RequestIdentity struct {
	UserID     uuid.UUID
	TenantID   uuid.UUID
	TenantName string
}

func ContextWithRequestIdentity(ctx context.Context, identity RequestIdentity) context.Context {
	return context.WithValue(ctx, requestIdentityContextKey{}, identity)
}

func RequestIdentityFromContext(ctx context.Context) (RequestIdentity, bool) {
	identity, ok := ctx.Value(requestIdentityContextKey{}).(RequestIdentity)
	return identity, ok
}

type IdentityStore interface {
	FindIdentityByClerkUserID(context.Context, string) (store.Identity, error)
	FindTenantByClerkOrgID(context.Context, string) (store.TenantIdentity, error)
	ResolveOrProvision(context.Context, string, string, string) (store.Identity, error)
}

type OrganizationDirectory interface {
	HasSoleOrganizationMembership(context.Context, string, string) (bool, error)
	OrganizationName(context.Context, string) (string, error)
}

type IdentityService struct {
	store     IdentityStore
	directory OrganizationDirectory
}

func NewIdentityService(identityStore IdentityStore, directory OrganizationDirectory) *IdentityService {
	return &IdentityService{store: identityStore, directory: directory}
}

func (identityService *IdentityService) Resolve(ctx context.Context, clerkUserID, clerkOrgID string) (RequestIdentity, error) {
	if clerkOrgID == "" {
		return RequestIdentity{}, ErrForbidden
	}
	hasSoleMembership, err := identityService.directory.HasSoleOrganizationMembership(ctx, clerkUserID, clerkOrgID)
	if err != nil {
		return RequestIdentity{}, ErrServiceUnavailable
	}
	if !hasSoleMembership {
		return RequestIdentity{}, ErrForbidden
	}

	existingIdentity, err := identityService.store.FindIdentityByClerkUserID(ctx, clerkUserID)
	if err == nil {
		if existingIdentity.ClerkOrgID != clerkOrgID {
			return RequestIdentity{}, ErrForbidden
		}
		return requestIdentity(existingIdentity), nil
	}
	if !errors.Is(err, store.ErrIdentityNotFound) {
		return RequestIdentity{}, ErrServiceUnavailable
	}

	tenant, err := identityService.store.FindTenantByClerkOrgID(ctx, clerkOrgID)
	if err == nil {
		return identityService.provision(ctx, clerkUserID, clerkOrgID, tenant.Name)
	}
	if !errors.Is(err, store.ErrIdentityNotFound) {
		return RequestIdentity{}, ErrServiceUnavailable
	}

	tenantName, err := identityService.directory.OrganizationName(ctx, clerkOrgID)
	if err != nil || strings.TrimSpace(tenantName) == "" {
		return RequestIdentity{}, ErrServiceUnavailable
	}
	return identityService.provision(ctx, clerkUserID, clerkOrgID, tenantName)
}

func (identityService *IdentityService) provision(ctx context.Context, clerkUserID, clerkOrgID, tenantName string) (RequestIdentity, error) {
	identity, err := identityService.store.ResolveOrProvision(ctx, clerkUserID, clerkOrgID, tenantName)
	if errors.Is(err, store.ErrTenantMismatch) {
		return RequestIdentity{}, ErrForbidden
	}
	if err != nil {
		return RequestIdentity{}, ErrServiceUnavailable
	}
	return requestIdentity(identity), nil
}

func requestIdentity(identity store.Identity) RequestIdentity {
	return RequestIdentity{
		UserID:     identity.UserID,
		TenantID:   identity.TenantID,
		TenantName: identity.TenantName,
	}
}
