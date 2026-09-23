package auth

import (
	"context"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/clerk/clerk-sdk-go/v2/organization"
)

type ClerkDirectory struct {
	client *organization.Client
}

func NewClerkDirectory(secretKey string) *ClerkDirectory {
	configuration := &clerk.ClientConfig{}
	configuration.Key = clerk.String(secretKey)
	return &ClerkDirectory{client: organization.NewClient(configuration)}
}

func (directory *ClerkDirectory) OrganizationName(ctx context.Context, clerkOrgID string) (string, error) {
	clerkOrganization, err := directory.client.Get(ctx, clerkOrgID)
	if err != nil {
		return "", err
	}
	return clerkOrganization.Name, nil
}
