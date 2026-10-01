package meta

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const graphVersion = "v25.0"

type Config struct {
	AppID                  string
	AppSecret              string
	LoginConfigID          string
	PartnerBusinessID      string
	PartnerSystemUserToken string
	RedirectURI            string
}

type Client struct {
	config   Config
	http     *http.Client
	graphURL string
}

func NewClient(config Config) *Client {
	return NewClientWithHTTP(config, http.DefaultTransport, "https://graph.facebook.com/"+graphVersion)
}

// NewClientWithHTTP replaces only the external network boundary.
func NewClientWithHTTP(config Config, transport http.RoundTripper, graphURL string) *Client {
	return &Client{config: config, graphURL: graphURL, http: &http.Client{
		Transport: transport, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *Client) AuthorizationURL(state string) string {
	query := url.Values{"client_id": {c.config.AppID}, "config_id": {c.config.LoginConfigID},
		"redirect_uri": {c.config.RedirectURI}, "response_type": {"code"}, "state": {state}}
	return "https://www.facebook.com/" + graphVersion + "/dialog/oauth?" + query.Encode()
}

func (c *Client) get(ctx context.Context, path string, query url.Values, token string, appAuthenticated bool, destination any) error {
	return c.request(ctx, http.MethodGet, path, query, token, appAuthenticated, destination)
}

func (c *Client) post(ctx context.Context, path string, form url.Values, token string, destination any) error {
	return c.request(ctx, http.MethodPost, path, form, token, false, destination)
}

func (c *Client) request(ctx context.Context, method, path string, query url.Values, token string, appAuthenticated bool, destination any) error {
	if query == nil {
		query = url.Values{}
	}
	if token != "" {
		proof := hmac.New(sha256.New, []byte(c.config.AppSecret))
		_, _ = proof.Write([]byte(token))
		query.Set("appsecret_proof", hex.EncodeToString(proof.Sum(nil)))
	}
	var request *http.Request
	var err error
	if method == http.MethodPost {
		request, err = http.NewRequestWithContext(ctx, method, c.graphURL+path, strings.NewReader(query.Encode()))
	} else {
		request, err = http.NewRequestWithContext(ctx, method, c.graphURL+path+"?"+query.Encode(), nil)
	}
	if err != nil {
		return ErrUnavailable
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return ErrUnavailable
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	if err != nil || len(body) > 2<<20 {
		return ErrUnavailable
	}
	var envelope struct {
		Error *struct {
			Code      int  `json:"code"`
			Subcode   int  `json:"error_subcode"`
			Transient bool `json:"is_transient"`
		} `json:"error"`
	}
	if err = json.Unmarshal(body, &envelope); err != nil {
		return ErrUnavailable
	}
	if envelope.Error != nil {
		slog.WarnContext(ctx, "Meta API rejected request", "http_status", response.StatusCode,
			"meta_code", envelope.Error.Code, "meta_subcode", envelope.Error.Subcode,
			"method", method, "endpoint", path[strings.LastIndex(path, "/")+1:])
		return graphError(response.StatusCode, envelope.Error.Code, envelope.Error.Subcode, envelope.Error.Transient, appAuthenticated)
	}
	if response.StatusCode != http.StatusOK || string(body) == "null" {
		return ErrUnavailable
	}
	if err = json.Unmarshal(body, destination); err != nil {
		return ErrUnavailable
	}
	return nil
}
