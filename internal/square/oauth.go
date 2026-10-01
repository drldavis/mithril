package square

import (
	"context"
	"net/http"
	"strings"
	"time"
)

type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	MerchantID   string    `json:"merchant_id"`
	ExpiresAt    time.Time `json:"expires_at"`
	TokenType    string    `json:"token_type"`
}

func (c *Client) ExchangeCode(ctx context.Context, code string) (Token, error) {
	return c.obtainToken(ctx, map[string]string{"client_id": c.options.ApplicationID, "client_secret": c.options.ApplicationSecret, "grant_type": "authorization_code", "code": code, "redirect_uri": c.options.RedirectURI}, false)
}

func (c *Client) RefreshToken(ctx context.Context, refresh string) (Token, error) {
	return c.obtainToken(ctx, map[string]string{"client_id": c.options.ApplicationID, "client_secret": c.options.ApplicationSecret, "grant_type": "refresh_token", "refresh_token": refresh}, true)
}

func (c *Client) obtainToken(ctx context.Context, input any, retry bool) (Token, error) {
	var token Token
	if err := c.request(ctx, http.MethodPost, "/oauth2/token", "", input, &token, retry); err != nil {
		return Token{}, err
	}
	if token.AccessToken == "" || token.RefreshToken == "" || token.MerchantID == "" || !strings.EqualFold(token.TokenType, "bearer") || !token.ExpiresAt.After(c.options.Now()) {
		return Token{}, ErrInvalidResponse
	}
	return token, nil
}

func (c *Client) MerchantName(ctx context.Context, token string) (string, error) {
	var result struct {
		Merchant *struct {
			BusinessName string `json:"business_name"`
		} `json:"merchant"`
	}
	if err := c.request(ctx, http.MethodGet, "/v2/merchants/me", token, nil, &result, true); err != nil {
		return "", err
	}
	if result.Merchant == nil {
		return "", ErrInvalidResponse
	}
	return result.Merchant.BusinessName, nil
}

func (c *Client) Locations(ctx context.Context, token string) ([]string, error) {
	var result struct {
		Locations []struct {
			ID string `json:"id"`
		} `json:"locations"`
	}
	if err := c.request(ctx, http.MethodGet, "/v2/locations", token, nil, &result, true); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(result.Locations))
	for _, location := range result.Locations {
		if location.ID == "" {
			return nil, ErrInvalidResponse
		}
		ids = append(ids, location.ID)
	}
	return ids, nil
}
