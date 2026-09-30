package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func awaitMetaBoundary(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not reach Meta boundary")
	}
}

func TestMetaCallbackSupersessionAndConcurrentClaims(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	old := h.authorize()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "access_token") && r.URL.Query().Get("code") == "old" {
			close(entered)
			<-release
		}
		return false
	})
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- h.callback(old, "old") }()
	awaitMetaBoundary(t, entered)
	newer := h.authorize()
	once.Do(func() { close(release) })
	response := <-result
	requireMetaRedirect(t, response, false)
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == newer.cookie.Name {
			t.Fatal("old callback cleared new cookie")
		}
	}
	requireMetaRedirect(t, h.callback(newer, "new"), true)
	if h.state().Meta.Status != "selection_required" {
		t.Fatal("latest callback failed")
	}
	h.boundary.set(nil)
	simultaneous := h.authorize()
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { responses <- h.callback(simultaneous, "concurrent") }()
	}
	successes := 0
	for range 2 {
		response := <-responses
		requireMetaStatus(t, response, 303)
		if response.Header().Get("Location") == "/connections?provider=meta&result=authorized" {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("successful callback claims = %d, want 1", successes)
	}
}

func TestMetaOldRequestsCannotAffectReconnectedCredentials(t *testing.T) {
	pool := migratedPostgres(t)
	for _, operation := range []string{"selection", "assets", "invalid token", "expires in flight"} {
		t.Run(operation, func(t *testing.T) {
			h := newMetaHarness(t, pool)
			h.connect("old")
			entered, release := make(chan struct{}), make(chan struct{})
			var blockOnce, releaseOnce sync.Once
			t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
			h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
				if r.Header.Get("Authorization") == "Bearer synthetic-token-extended-old" && strings.HasSuffix(r.URL.Path, "owned_ad_accounts") {
					blockOnce.Do(func() { close(entered); <-release })
					if operation == "invalid token" {
						writeMetaJSON(w, map[string]any{"error": map[string]any{"code": 190}})
						return true
					}
				}
				if operation == "expires in flight" && r.URL.Path == "/v25.0/debug_token" {
					data := userMetaInspection()
					data["expires_at"] = h.clock.unix.Load() + 1
					writeMetaJSON(w, map[string]any{"data": data})
					return true
				}
				return false
			})
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				if operation == "selection" {
					result <- h.request("PUT", metaBase+"/selection", metaSelectionBody)
				} else {
					result <- h.request("GET", metaBase+"/assets", "")
				}
			}()
			awaitMetaBoundary(t, entered)
			if operation == "expires in flight" {
				h.clock.unix.Add(2)
			} else {
				h.connect("new")
			}
			releaseOnce.Do(func() { close(release) })
			requireMetaError(t, <-result, 409, "connection_not_ready")
			expected := "selection_required"
			if operation == "expires in flight" {
				expected = "needs_reauthorization"
			}
			if got := h.state(); got.Meta.Status != expected || got.Meta.AdAccount != nil {
				t.Fatalf("old request modified replacement: %+v", got.Meta)
			}
			other := h.requestWithToken("GET", "/api/v1/connections", "", h.otherToken)
			var otherState connectionsResponse
			if err := json.Unmarshal(other.Body.Bytes(), &otherState); err != nil || otherState.Meta.Status != "disconnected" {
				t.Fatal("race crossed tenant boundary")
			}
			if operation != "expires in flight" {
				requireMetaStatus(t, h.request("GET", metaBase+"/assets", ""), 200)
			}
		})
	}
}

// This lock is a database-boundary fault injection, not a read of application state.
func blockMetaWrites(t *testing.T, pool *pgxpool.Pool) (func(), func()) {
	t.Helper()
	connection, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	const lockID = 736291
	if _, err := connection.Exec(context.Background(), "SELECT pg_advisory_lock($1)", lockID); err != nil {
		connection.Release()
		t.Fatal(err)
	}
	_, err = pool.Exec(context.Background(), `CREATE FUNCTION delay_meta_write() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN
            IF TG_OP = 'INSERT' OR NEW.credentials_ciphertext IS DISTINCT FROM OLD.credentials_ciphertext
                OR NEW.meta_ad_account_id IS DISTINCT FROM OLD.meta_ad_account_id THEN
                PERFORM pg_advisory_xact_lock(736291);
            END IF;
            RETURN NEW;
        END $$;
        CREATE TRIGGER delay_meta_write BEFORE INSERT OR UPDATE ON provider_connections
        FOR EACH ROW EXECUTE FUNCTION delay_meta_write();`)
	if err != nil {
		_, _ = connection.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", lockID)
		connection.Release()
		t.Fatal(err)
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			if _, err := connection.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", lockID); err != nil {
				t.Error(err)
			}
			connection.Release()
		})
	}
	t.Cleanup(func() {
		release()
		if _, err := pool.Exec(context.Background(), `DROP TRIGGER delay_meta_write ON provider_connections; DROP FUNCTION delay_meta_write();`); err != nil {
			t.Error(err)
		}
	})
	await := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			var waiting bool
			err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND objid = $1 AND NOT granted)", lockID).Scan(&waiting)
			if err != nil {
				t.Fatal(err)
			}
			if waiting {
				return
			}
			select {
			case <-ticker.C:
			case <-ctx.Done():
				t.Fatal("HTTP operation did not reach database write barrier")
			}
		}
	}
	return await, release
}

func TestMetaDatabaseWaitCannotCommitExpiredOperation(t *testing.T) {
	pool := migratedPostgres(t)
	for _, scenario := range []string{"selection expiry", "callback token expiry", "callback attempt expiry"} {
		t.Run(scenario, func(t *testing.T) {
			h := newMetaHarness(t, pool)
			h.connect("previous")
			requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
			deadline := h.clock.unix.Load() + 60
			h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/v25.0/debug_token" || scenario == "callback attempt expiry" {
					return false
				}
				data := userMetaInspection()
				data["expires_at"] = deadline
				writeMetaJSON(w, map[string]any{"data": data})
				return true
			})
			var attempt metaAttempt
			if scenario != "selection expiry" {
				attempt = h.authorize()
			}
			await, release := blockMetaWrites(t, pool)
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				if scenario == "selection expiry" {
					result <- h.request("PUT", metaBase+"/selection", `{"ad_account_id":"act_124"}`)
				} else {
					result <- h.callback(attempt, "expired-replacement")
				}
			}()
			await()
			advance := int64(60)
			if scenario == "callback attempt expiry" {
				advance = 600
			}
			h.clock.unix.Add(advance)
			release()
			response := <-result
			if scenario == "selection expiry" {
				requireMetaError(t, response, 409, "connection_not_ready")
			} else {
				requireMetaRedirect(t, response, false)
			}
			state := h.state()
			expected := "delivery_authorization_required"
			if scenario == "selection expiry" {
				expected = "needs_reauthorization"
			}
			if state.Meta.Status != expected || state.Meta.AdAccount == nil || state.Meta.AdAccount.ID != "act_123" {
				t.Fatalf("expired write changed previous connection: %+v", state.Meta)
			}
			if scenario != "selection expiry" {
				h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
					if r.URL.Path == "/v25.0/debug_token" && r.URL.Query().Get("input_token") != "synthetic-token-extended-previous" {
						t.Error("expired callback replaced credential")
					}
					return false
				})
				requireMetaStatus(t, h.request("GET", metaBase+"/assets", ""), 200)
			}
		})
	}
}

func TestMetaAssetReadCannotSucceedAfterDatabaseWaitPastExpiry(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	deadline := h.clock.unix.Load() + 60
	entered, releaseNetwork := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseNetwork) }) })
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/debug_token" {
			data := userMetaInspection()
			data["expires_at"] = deadline
			writeMetaJSON(w, map[string]any{"data": data})
			return true
		}
		if r.URL.Path == "/v25.0/999/owned_ad_accounts" {
			close(entered)
			<-releaseNetwork
		}
		return false
	})
	h.connect("finite")
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- h.request("GET", metaBase+"/assets", "") }()
	awaitMetaBoundary(t, entered)
	transaction, err := h.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = transaction.Rollback(context.Background()) }()
	if _, err = transaction.Exec(context.Background(), "LOCK TABLE provider_connections IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	releaseOnce.Do(func() { close(releaseNetwork) })
	// Observe only the database lock barrier, never application rows.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting bool
		err = h.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks
            WHERE locktype='relation' AND relation='provider_connections'::regclass
                AND mode='AccessShareLock' AND NOT granted)`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("asset response did not reach database read barrier")
		}
	}
	h.clock.unix.Add(60)
	if err := transaction.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	requireMetaError(t, <-result, 409, "connection_not_ready")
	if h.state().Meta.Status != "needs_reauthorization" {
		t.Fatal("expired connection reported ready")
	}
}
