package meta

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"time"
)

var numericID = regexp.MustCompile(`^[0-9]+$`)
var accountID = regexp.MustCompile(`^act_[0-9]+$`)

func ValidDatasetID(value string) bool { return len(value) <= 128 && numericID.MatchString(value) }
func ValidAccountID(value string) bool { return len(value) <= 128 && accountID.MatchString(value) }

type Token struct {
	AccessToken string
	ExpiresAt   *time.Time
}

type Inspection struct {
	Subject   string
	Type      string
	ExpiresAt *time.Time
}

func (c *Client) ExchangeCode(ctx context.Context, code string, now time.Time) (Token, error) {
	var wire struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   *int64 `json:"expires_in"`
	}
	err := c.get(ctx, "/oauth/access_token", url.Values{
		"client_id": {c.config.AppID}, "client_secret": {c.config.AppSecret},
		"redirect_uri": {c.config.RedirectURI}, "code": {code},
	}, "", true, &wire)
	if err != nil {
		return Token{}, err
	}
	if wire.AccessToken == "" || (wire.ExpiresIn != nil && (*wire.ExpiresIn < 0 || *wire.ExpiresIn > 3153600000)) {
		return Token{}, ErrUnavailable
	}
	result := Token{AccessToken: wire.AccessToken}
	if wire.ExpiresIn != nil && *wire.ExpiresIn > 0 {
		expiry := now.Add(time.Duration(*wire.ExpiresIn) * time.Second)
		result.ExpiresAt = &expiry
	}
	return result, nil
}

func (c *Client) ExtendUserToken(ctx context.Context, token string, now time.Time) (Token, error) {
	var wire struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	err := c.post(ctx, "/oauth/access_token", url.Values{
		"grant_type": {"fb_exchange_token"}, "client_id": {c.config.AppID},
		"client_secret": {c.config.AppSecret}, "fb_exchange_token": {token},
	}, "", &wire)
	if err != nil {
		return Token{}, err
	}
	if wire.AccessToken == "" || wire.ExpiresIn <= 0 || wire.ExpiresIn > 3153600000 {
		return Token{}, ErrUnavailable
	}
	expiry := now.Add(time.Duration(wire.ExpiresIn) * time.Second)
	return Token{AccessToken: wire.AccessToken, ExpiresAt: &expiry}, nil
}

func (c *Client) InspectToken(ctx context.Context, token string) (Inspection, error) {
	var wire struct {
		Data *struct {
			AppID         string          `json:"app_id"`
			Valid         *bool           `json:"is_valid"`
			Subject       string          `json:"user_id"`
			Type          string          `json:"type"`
			Scopes        []string        `json:"scopes"`
			ExpiresAt     *int64          `json:"expires_at"`
			DataExpiresAt json.RawMessage `json:"data_access_expires_at"`
		} `json:"data"`
	}
	err := c.get(ctx, "/debug_token", url.Values{"input_token": {token}}, c.config.AppID+"|"+c.config.AppSecret, true, &wire)
	if err != nil {
		return Inspection{}, err
	}
	data := wire.Data
	if data == nil || data.Valid == nil {
		return Inspection{}, ErrUnavailable
	}
	if !*data.Valid {
		return Inspection{}, ErrAuthorization
	}
	if data.AppID != c.config.AppID || !ValidDatasetID(data.Subject) ||
		(data.Type != "USER" && data.Type != "SYSTEM_USER") || data.Scopes == nil ||
		data.ExpiresAt == nil || *data.ExpiresAt < 0 {
		return Inspection{}, ErrUnavailable
	}
	scopes := make(map[string]bool)
	for _, scope := range data.Scopes {
		scopes[scope] = true
	}
	requiredScopes := []string{"ads_management", "business_management"}
	if data.Type == "SYSTEM_USER" {
		requiredScopes = []string{"ads_read", "ads_management", "business_management"}
	}
	for _, scope := range requiredScopes {
		if !scopes[scope] {
			return Inspection{}, ErrAuthorization
		}
	}
	var dataExpiry *int64
	if len(data.DataExpiresAt) != 0 {
		if err := json.Unmarshal(data.DataExpiresAt, &dataExpiry); err != nil || dataExpiry == nil || *dataExpiry < 0 {
			return Inspection{}, ErrUnavailable
		}
	}
	return Inspection{Subject: data.Subject, Type: data.Type, ExpiresAt: EarlierExpiry(unixExpiry(data.ExpiresAt), unixExpiry(dataExpiry))}, nil
}

func (c *Client) ValidateUserIdentity(ctx context.Context, token, subject string) error {
	var wire struct {
		ID string `json:"id"`
	}
	if err := c.get(ctx, "/me", url.Values{"fields": {"id"}}, token, false, &wire); err != nil {
		return err
	}
	if wire.ID != subject {
		return ErrUnavailable
	}
	return nil
}

func unixExpiry(value *int64) *time.Time {
	if value == nil || *value == 0 {
		return nil
	}
	expiry := time.Unix(*value, 0)
	return &expiry
}

func EarlierExpiry(first, second *time.Time) *time.Time {
	if first == nil {
		return second
	}
	if second == nil || first.Before(*second) {
		return first
	}
	return second
}
