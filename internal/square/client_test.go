package square_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/square"
)

type transport struct{ target *url.URL }

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.URL.Host = t.target.Host
	clone.URL.Scheme = t.target.Scheme
	return http.DefaultTransport.RoundTrip(clone)
}
func client(t *testing.T, handler http.HandlerFunc, sleep func(context.Context, time.Duration) error) *square.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)
	return square.NewClient(square.Options{ApplicationID: "application", ApplicationSecret: "private-secret", Environment: "production", RedirectURI: "https://app.test/oauth/square/callback", HTTP: &http.Client{Transport: transport{target}}, Sleep: sleep})
}
func TestSquareNetworkRetriesAndRequestContract(t *testing.T) {
	var calls atomic.Int32
	var waits []time.Duration
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Square-Version") != square.Version || r.Header.Get("Authorization") != "Bearer private-token" {
			t.Error("request headers")
		}
		if r.URL.Query().Get("location_id") != "loc" || r.URL.Query().Get("sort_field") != "UPDATED_AT" || r.URL.Query().Get("begin_time") != "1970-01-01T00:00:00Z" {
			t.Error("payment filters")
		}
		if calls.Add(1) < 3 {
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(429)
			_, _ = io.WriteString(w, `{"errors":[{"code":"RATE_LIMITED"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"payments":[],"cursor":"next"}`)
	}, func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil })
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	page, err := c.Payments(ctx, "private-token", "loc", time.Now().Add(-time.Hour), time.Now(), "")
	if err != nil || page.Cursor != "next" || calls.Load() != 3 || len(waits) != 2 || waits[0] < 3*time.Second {
		t.Fatalf("retry contract: %v %d %v", err, calls.Load(), waits)
	}
	target, _ := url.Parse(c.AuthorizationURL("random"))
	if target.Host != "connect.squareup.com" || target.Query().Get("session") != "false" {
		t.Fatal("production authorization URL")
	}
}
func TestSquareCodeExchangeIsNotRetriedAndResponsesStaySafe(t *testing.T) {
	var calls atomic.Int32
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(503)
		_, _ = io.WriteString(w, `{"error":"private-secret private-token"}`)
	}, nil)
	_, err := c.ExchangeCode(context.Background(), "private-code")
	if err == nil || calls.Load() != 1 || strings.Contains(err.Error(), "private") {
		t.Fatalf("code retry or unsafe error: %v %d", err, calls.Load())
	}
}
func TestSquareRejectsRedirectOversizeMalformedAndUnboundedRetry(t *testing.T) {
	for _, scenario := range []string{"redirect", "oversize", "malformed", "rate-limit", "missing-profile"} {
		t.Run(scenario, func(t *testing.T) {
			var calls atomic.Int32
			c := client(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch scenario {
				case "redirect":
					w.Header().Set("Location", "https://elsewhere.test/secret")
					w.WriteHeader(302)
				case "oversize":
					_, _ = io.WriteString(w, strings.Repeat("x", 4*1024*1024+1))
				case "malformed":
					_, _ = io.WriteString(w, `{"customer":`)
				case "rate-limit":
					w.Header().Set("Retry-After", "60")
					w.WriteHeader(429)
					_, _ = io.WriteString(w, `{}`)
				default:
					_, _ = io.WriteString(w, `{}`)
				}
			}, nil)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, err := c.Customer(ctx, "token", "customer")
			if err == nil || calls.Load() != 1 {
				t.Fatalf("invalid response accepted/retried %v %d", err, calls.Load())
			}
		})
	}
}
func TestSquareCancellationAndSourceTimestampValidation(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err := c.Locations(ctx, "token")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancellation %v", err)
	}
	c = client(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"payment":{"id":"p","location_id":"l","status":"COMPLETED","updated_at":"bad","amount_money":{"amount":1,"currency":"USD"}}}`)
	}, nil)
	if _, err := c.Payment(context.Background(), "token", "p"); !errors.Is(err, square.ErrInvalidResponse) {
		t.Fatalf("bad timestamp: %v", err)
	}
}
