package integration_test

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/handler"
	"github.com/drldavis/mithril/internal/httpapi"
	"github.com/drldavis/mithril/internal/store"
)

func TestWaitlistPublicSignup(t *testing.T) {
	pool := migratedPostgres(t)
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("homepage"), 0600); err != nil {
		t.Fatal(err)
	}
	router, err := httpapi.New(pool, staticDir, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, httpapi.PublicRoutes{Waitlist: handler.NewWaitlist(store.New(pool))})
	if err != nil {
		t.Fatal(err)
	}
	post := func(body, contentType string) int {
		req := httptest.NewRequest("POST", "/api/v1/waitlist", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response.Code
	}
	for _, body := range []string{`{"email":"  Person@Example.com  "}`, `{"email":"person@example.com"}`} {
		if status := post(body, "application/json"); status != 204 {
			t.Fatalf("signup status = %d, want 204", status)
		}
	}
	// SQL is the intended read interface for this waitlist; there is no public listing endpoint.
	var count int
	var email string
	var createdAt time.Time
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM waitlist_signups").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("signup count = %d, want 1", count)
	}
	if err := pool.QueryRow(context.Background(), "SELECT email, created_at FROM waitlist_signups").Scan(&email, &createdAt); err != nil {
		t.Fatal(err)
	}
	if email != "person@example.com" || createdAt.IsZero() {
		t.Fatalf("invalid saved signup: %q, %v", email, createdAt)
	}
	if status := post(`{"email":"PERSON@example.com"}`, "application/json"); status != 204 {
		t.Fatal(status)
	}
	var after time.Time
	if err := pool.QueryRow(context.Background(), "SELECT created_at FROM waitlist_signups").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !after.Equal(createdAt) {
		t.Fatal("duplicate signup changed the original timestamp")
	}
	for _, body := range []string{`{}`, `null`, `{"email":"bad"}`, `{"email":"Name <person@example.com>"}`, `{"email":"a@example.com","extra":true}`, `{"email":"a@example.com"} {}`, `{"email":123}`, `{"email":"` + strings.Repeat("a", 1025) + `@example.com"}`} {
		if status := post(body, "application/json"); status != 400 {
			t.Fatalf("invalid request status = %d, want 400", status)
		}
	}
	if status := post(`{"email":"other@example.com"}`, "text/plain"); status != 400 {
		t.Fatalf("content type status = %d", status)
	}
	pool.Close()
	if status := post(`{"email":"other@example.com"}`, "application/json"); status != 503 {
		t.Fatalf("unavailable database status = %d, want 503", status)
	}
}
