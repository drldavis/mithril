package square

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

type Contact struct{ email, phone, name string }

func (c Contact) Email() string { return c.email }

func (c Contact) Name() string { return c.name }

func (c Contact) Phone() string { return c.phone }

func (c Contact) String() string { return "[square contact]" }

func (c *Client) Customer(ctx context.Context, token, id string) (Contact, error) {
	var result struct {
		Customer *struct {
			GivenName  string `json:"given_name"`
			FamilyName string `json:"family_name"`
			Email      string `json:"email_address"`
			Phone      string `json:"phone_number"`
		} `json:"customer"`
	}
	if err := c.request(ctx, http.MethodGet, "/v2/customers/"+url.PathEscape(id), token, nil, &result, true); err != nil {
		return Contact{}, err
	}
	if result.Customer == nil {
		return Contact{}, ErrInvalidResponse
	}
	return Contact{email: result.Customer.Email, phone: result.Customer.Phone, name: strings.TrimSpace(result.Customer.GivenName + " " + result.Customer.FamilyName)}, nil
}
