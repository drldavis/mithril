package auth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/clerk/clerk-sdk-go/v2/user"
)

func TestClerkDirectoryRequiresOneMatchingOrganizationMembership(t *testing.T) {
	tests := []struct {
		name         string
		responseBody string
		wantAllowed  bool
	}{
		{
			name:         "one matching membership",
			responseBody: `{"data":[{"id":"membership_current","organization":{"id":"org_current"}}],"total_count":1}`,
			wantAllowed:  true,
		},
		{
			name:         "one different membership",
			responseBody: `{"data":[{"id":"membership_other","organization":{"id":"org_other"}}],"total_count":1}`,
		},
		{
			name:         "multiple memberships",
			responseBody: `{"data":[{"id":"membership_current","organization":{"id":"org_current"}},{"id":"membership_other","organization":{"id":"org_other"}}],"total_count":2}`,
		},
		{
			name:         "no memberships",
			responseBody: `{"data":[],"total_count":0}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				if request.URL.Path != "/users/user_current/organization_memberships" {
					t.Fatalf("path = %q", request.URL.Path)
				}
				if request.URL.Query().Get("limit") != "2" {
					t.Fatalf("limit = %q", request.URL.Query().Get("limit"))
				}
				response.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(response, test.responseBody)
			}))
			defer server.Close()

			configuration := &clerk.ClientConfig{}
			configuration.URL = clerk.String(server.URL)
			configuration.Key = clerk.String("sk_test_directory")
			directory := &ClerkDirectory{userClient: user.NewClient(configuration)}

			allowed, err := directory.HasSoleOrganizationMembership(context.Background(), "user_current", "org_current")
			if err != nil {
				t.Fatalf("check organization memberships: %v", err)
			}
			if allowed != test.wantAllowed {
				t.Fatalf("allowed = %t, want %t", allowed, test.wantAllowed)
			}
		})
	}
}

func TestClerkDirectoryReportsMembershipLookupFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		http.Error(response, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	configuration := &clerk.ClientConfig{}
	configuration.URL = clerk.String(server.URL)
	configuration.Key = clerk.String("sk_test_directory")
	directory := &ClerkDirectory{userClient: user.NewClient(configuration)}

	if _, err := directory.HasSoleOrganizationMembership(context.Background(), "user_current", "org_current"); err == nil {
		t.Fatal("membership lookup error = nil")
	}
}
