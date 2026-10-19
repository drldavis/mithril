package square

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const Version = "2026-09-16"

type Options struct {
	ApplicationID     string
	ApplicationSecret string
	Environment       string
	RedirectURI       string
	HTTP              *http.Client
	Now               func() time.Time
	Sleep             func(context.Context, time.Duration) error
}

type Client struct {
	options Options
	http    *http.Client
	baseURL string
}

func NewClient(options Options) *Client {
	transport := http.DefaultTransport
	if options.HTTP != nil && options.HTTP.Transport != nil {
		transport = options.HTTP.Transport
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Sleep == nil {
		options.Sleep = sleep
	}
	base := "https://connect.squareup.com"
	if options.Environment == "sandbox" {
		base = "https://connect.squareupsandbox.com"
	}
	return &Client{options: options, baseURL: base, http: &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *Client) AuthorizationURL(state string) string {
	base := "https://connect.squareup.com/oauth2/authorize"
	if c.options.Environment == "sandbox" {
		base = "https://squareupsandbox.com/oauth2/authorize"
	}
	q := url.Values{"client_id": {c.options.ApplicationID}, "scope": {"MERCHANT_PROFILE_READ PAYMENTS_READ CUSTOMERS_READ"}, "state": {state}, "redirect_uri": {c.options.RedirectURI}}
	if c.options.Environment == "production" {
		q.Set("session", "false")
	}
	return base + "?" + q.Encode()
}

func (c *Client) SecureCookie() bool { return strings.HasPrefix(c.options.RedirectURI, "https://") }

func (c *Client) request(ctx context.Context, method, path, token string, input, output any, retry bool) error {
	var body []byte
	if input != nil {
		var err error
		body, err = json.Marshal(input)
		if err != nil {
			return ErrInvalidResponse
		}
	}
	attempts := 1
	if retry {
		attempts = 3
	}
	for attempt := 0; attempt < attempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
		if err != nil {
			return ErrUnavailable
		}
		req.Header.Set("Square-Version", Version)
		req.Header.Set("Accept", "application/json")
		if input != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := c.http.Do(req)
		transient := err != nil
		delay := time.Duration(float64(250*time.Millisecond*time.Duration(1<<attempt)) * (0.5 + rand.Float64()/2))
		result := ErrUnavailable
		if err == nil {
			data, readErr := io.ReadAll(io.LimitReader(response.Body, 4*1024*1024+1))
			_ = response.Body.Close()
			if readErr != nil {
				transient = true
			} else if len(data) > 4*1024*1024 {
				return ErrInvalidResponse
			} else {
				result = providerError(response.StatusCode, data)
				if response.StatusCode >= 200 && response.StatusCode < 300 && result == nil {
					if err := json.Unmarshal(data, output); err != nil {
						return ErrInvalidResponse
					}
					return nil
				}
				transient = response.StatusCode == 429 || response.StatusCode >= 500
			}
			if value := response.Header.Get("Retry-After"); value != "" {
				if seconds, e := strconv.ParseInt(value, 10, 32); e == nil && seconds > 0 {
					delay = max(delay, time.Duration(seconds)*time.Second)
				} else if until, e := http.ParseTime(value); e == nil {
					delay = max(delay, until.Sub(c.options.Now()))
				}
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !transient || attempt+1 == attempts {
			return result
		}
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
			return ErrUnavailable
		}
		// A request without a caller deadline must still have bounded retry waiting.
		if _, bounded := ctx.Deadline(); !bounded && delay > 10*time.Second {
			return ErrUnavailable
		}
		if err := c.options.Sleep(ctx, delay); err != nil {
			return err
		}
	}
	return ErrUnavailable
}

func providerError(status int, body []byte) error {
	var envelope struct {
		Error  string `json:"error"`
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	if json.Unmarshal(body, &envelope) != nil {
		return ErrInvalidResponse
	}
	codes := []string{envelope.Error}
	for _, e := range envelope.Errors {
		codes = append(codes, e.Code)
	}
	for _, code := range codes {
		switch code {
		case "invalid_grant", "access_denied":
			return ErrGrant
		case "ACCESS_TOKEN_EXPIRED", "ACCESS_TOKEN_REVOKED", "UNAUTHORIZED":
			return ErrAccessToken
		case "INSUFFICIENT_SCOPES":
			return ErrPermission
		}
	}
	if status == 401 {
		return ErrAccessToken
	}
	if status == 404 {
		return ErrNotFound
	}
	if status < 200 || status >= 300 || envelope.Error != "" || len(envelope.Errors) > 0 {
		return ErrUnavailable
	}
	return nil
}

// Sandbox reports whether this client can only call Square sandbox endpoints.
func (c *Client) Sandbox() bool { return c.options.Environment == "sandbox" }
