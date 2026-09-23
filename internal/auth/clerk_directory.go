package auth

import (
	"context"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/clerk/clerk-sdk-go/v2/organization"
	"github.com/clerk/clerk-sdk-go/v2/user"
)

type ClerkDirectory struct {
	organizationClient *organization.Client
	userClient         *user.Client
}

func NewClerkDirectory(secretKey string) *ClerkDirectory {
	configuration := &clerk.ClientConfig{}
	configuration.Key = clerk.String(secretKey)
	return &ClerkDirectory{
		organizationClient: organization.NewClient(configuration),
		userClient:         user.NewClient(configuration),
	}
}

func (directory *ClerkDirectory) HasSoleOrganizationMembership(ctx context.Context, clerkUserID, clerkOrgID string) (bool, error) {
	limit := int64(2)
	memberships, err := directory.userClient.ListOrganizationMemberships(
		ctx,
		clerkUserID,
		&user.ListOrganizationMembershipsParams{
			ListParams: clerk.ListParams{Limit: &limit},
		},
	)
	if err != nil {
		return false, err
	}
	return memberships.TotalCount == 1 &&
		len(memberships.OrganizationMemberships) == 1 &&
		memberships.OrganizationMemberships[0].Organization != nil &&
		memberships.OrganizationMemberships[0].Organization.ID == clerkOrgID, nil
}

func (directory *ClerkDirectory) OrganizationName(ctx context.Context, clerkOrgID string) (string, error) {
	clerkOrganization, err := directory.organizationClient.Get(ctx, clerkOrgID)
	if err != nil {
		return "", err
	}
	return clerkOrganization.Name, nil
}
