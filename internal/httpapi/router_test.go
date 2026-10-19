package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drldavis/mithril/internal/httpapi"
)

type healthBoundary struct{ err error }

func (boundary healthBoundary) Ping(context.Context) error { return boundary.err }

func TestHealthReportsDatabaseAvailabilityWithoutDetails(t *testing.T) {
	staticDir := testStaticDir(t)
	tests := []struct {
		name       string
		database   healthBoundary
		wantStatus int
		wantBody   string
	}{
		{name: "available", wantStatus: http.StatusOK, wantBody: `{"status":"ok"}`},
		{name: "unavailable", database: healthBoundary{err: errors.New("password=secret")}, wantStatus: http.StatusServiceUnavailable, wantBody: `{"status":"unavailable"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			router, err := httpapi.New(test.database, staticDir, discardLogger(), nil)
			if err != nil {
				t.Fatalf("New() error = %v", err)
			}
			request := httptest.NewRequest(http.MethodGet, "/health", nil)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
			if got := response.Body.String(); got != test.wantBody+"\n" {
				t.Fatalf("body = %q, want %q", got, test.wantBody+"\n")
			}
			if test.name == "unavailable" && bytes.Contains(response.Body.Bytes(), []byte("secret")) {
				t.Fatal("health response leaked database error")
			}
		})
	}
}

func TestUnknownAPIRouteUsesErrorEnvelope(t *testing.T) {
	router, err := httpapi.New(healthBoundary{}, testStaticDir(t), discardLogger(), nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/missing", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", response.Code)
	}
	var body struct {
		Error struct {
			Code      string `json:"code"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Error.Code != "not_found" || body.Error.RequestID == "" {
		t.Fatalf("error = %+v, want not_found with request ID", body.Error)
	}
}

func TestRequestLogUsesRouteWithoutQueryParameters(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	router, err := httpapi.New(healthBoundary{}, testStaticDir(t), logger, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/dashboard?email=person@example.com", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if strings.Contains(logs.String(), "person@example.com") {
		t.Fatalf("request log includes query parameter: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "route=/*") {
		t.Fatalf("request log = %q, want matched route", logs.String())
	}
}

func TestFrontendRouteUsesSPAFallback(t *testing.T) {
	router, err := httpapi.New(healthBoundary{}, testStaticDir(t), discardLogger(), nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != "<main>Mithril</main>" {
		t.Fatalf("response = %d %q, want SPA index", response.Code, response.Body.String())
	}
	if cache := response.Header().Get("Cache-Control"); cache != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", cache)
	}
}

func TestFrontendIndexIsNotCached(t *testing.T) {
	router, err := httpapi.New(healthBoundary{}, testStaticDir(t), discardLogger(), nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/index.html", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != "<main>Mithril</main>" {
		t.Fatalf("response = %d %q, want SPA index", response.Code, response.Body.String())
	}
	if cache := response.Header().Get("Cache-Control"); cache != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", cache)
	}
}

func TestFingerprintedAssetIsCachedImmutably(t *testing.T) {
	staticDir := testStaticDir(t)
	assetDir := filepath.Join(staticDir, "assets")
	if err := os.Mkdir(assetDir, 0o700); err != nil {
		t.Fatalf("create asset directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetDir, "index-AbCd1234.js"), []byte("asset"), 0o600); err != nil {
		t.Fatalf("write test asset: %v", err)
	}
	router, err := httpapi.New(healthBoundary{}, staticDir, discardLogger(), nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/assets/index-AbCd1234.js", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != "asset" {
		t.Fatalf("response = %d %q, want asset", response.Code, response.Body.String())
	}
	if cache := response.Header().Get("Cache-Control"); cache != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q, want immutable", cache)
	}
}

func TestNewRequiresFrontendIndex(t *testing.T) {
	_, err := httpapi.New(healthBoundary{}, t.TempDir(), discardLogger(), nil)
	if err == nil {
		t.Fatal("New() error = nil, want missing frontend error")
	}
}

func testStaticDir(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "index.html"), []byte("<main>Mithril</main>"), 0o600); err != nil {
		t.Fatalf("write test index: %v", err)
	}
	return directory
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestPrivacyPolicyIsPublicAndIndependentOfDatabaseHealth(t *testing.T) {
	router, err := httpapi.New(healthBoundary{err: errors.New("database unavailable")}, testStaticDir(t), discardLogger(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run(method, func(t *testing.T) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(method, "/privacy", nil))
			if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/html; charset=UTF-8" {
				t.Fatalf("privacy response: %d %s", response.Code, response.Header().Get("Content-Type"))
			}
			if method == http.MethodHead {
				if response.Body.Len() != 0 {
					t.Fatal("HEAD returned a body")
				}
				return
			}
			for _, content := range []string{"<h1>Privacy policy</h1>", "Flywheel, operated by Dallin Davis", "dallinrldavis@gmail.com", "Retention and deletion", "Meta", "Square"} {
				if !strings.Contains(response.Body.String(), content) {
					t.Fatalf("policy missing %q", content)
				}
			}
			if strings.Contains(response.Body.String(), "<script") {
				t.Fatal("public policy should not require the frontend application")
			}
		})
	}
}
