package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/service"
)

func TestSquarePaymentFactsCompletionAndServerContacts(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	initial := squarePayment("controlled", "location-a", f.clock.Now(), "customer-a")
	f.addPayment(initial)
	test, err := f.service.PrepareTestPayment(context.Background(), f.tenant, "controlled")
	if err != nil || test.Email() != "private@example.test" {
		t.Fatalf("controlled test %v", err)
	}
	expectOutcome(t, test.Payment, "ignored", "tracking_inactive")
	f.clock.Advance(time.Minute)
	start := f.activate(t)
	repeat := f.activate(t)
	if !repeat.Equal(start) {
		t.Fatal("activation was reset")
	}
	f.clock.Advance(time.Minute)
	at := f.clock.Now()
	deposit := squarePayment("deposit", "location-a", at, "customer-a")
	deposit["card_details"] = map[string]any{"card_payment_timeline": map[string]any{"captured_at": start}}
	balance := squarePayment("balance", "location-a", at, "")
	balance["amount_money"] = map[string]any{"amount": int64(20000), "currency": "CAD"}
	pending := squarePayment("pending", "location-a", at, "customer-a")
	pending["status"] = "PENDING"
	f.addPayment(deposit)
	f.addPayment(balance)
	f.addPayment(pending)
	f.sync(t)
	expectOutcome(t, f.facts(t, "controlled"), "ignored", "before_tracking_start")
	first := f.facts(t, "deposit")
	expectOutcome(t, first, "eligible", "")
	if !first.CompletedAt.Equal(start) || first.AmountMinor != 10000 || first.Currency != "USD" {
		t.Fatalf("payment facts %+v", first)
	}
	expectOutcome(t, f.facts(t, "balance"), "waiting_customer", "customer_not_linked")
	if _, err := f.service.GetPayment(context.Background(), f.tenant, "pending"); err == nil {
		t.Fatal("pending provider payment persisted")
	}
	f.clock.Advance(time.Hour)
	f.network.change(func(n *squareNetwork) {
		deposit["updated_at"] = f.clock.Now()
		deposit["card_details"] = map[string]any{"card_payment_timeline": map[string]any{"captured_at": f.clock.Now()}}
		balance["updated_at"] = f.clock.Now()
		balance["customer_id"] = "customer-a"
		pending["updated_at"] = f.clock.Now()
		pending["status"] = "COMPLETED"
	})
	f.reconstruct()
	f.sync(t)
	if !f.facts(t, "deposit").CompletedAt.Equal(start) || !f.facts(t, "balance").CompletedAt.Equal(at) {
		t.Fatal("completion changed after update/restart")
	}
	expectOutcome(t, f.facts(t, "balance"), "eligible", "")
	expectOutcome(t, f.facts(t, "pending"), "eligible", "")
	prepared, err := f.service.PreparePayment(context.Background(), f.tenant, "deposit")
	if err != nil || prepared.Email() != "private@example.test" || prepared.Phone() != "+15555550123" {
		t.Fatalf("live candidates unavailable: %v", err)
	}
	serialized, _ := json.Marshal(prepared)
	checkSafe(t, string(serialized))
	f.network.change(func(n *squareNetwork) {
		n.customers["customer-a"] = map[string]any{"email_address": "changed@example.test"}
	})
	prepared, err = f.service.PreparePayment(context.Background(), f.tenant, "deposit")
	if err != nil || prepared.Email() != "changed@example.test" {
		t.Fatal("contacts cached instead of retrieved")
	}
	page, err := f.service.ListPayments(context.Background(), f.tenant, service.SquarePaymentQuery{Limit: 2})
	if err != nil || len(page.Payments) != 2 || page.NextCursor == "" {
		t.Fatal("first payment page")
	}
	next, err := f.service.ListPayments(context.Background(), f.tenant, service.SquarePaymentQuery{Limit: 2, Cursor: page.NextCursor})
	if err != nil || len(next.Payments) != 2 || next.NextCursor != "" {
		t.Fatal("second payment page")
	}
	other, err := f.service.ListPayments(context.Background(), f.other, service.SquarePaymentQuery{Cursor: page.NextCursor})
	if err != nil || len(other.Payments) != 0 {
		t.Fatal("cursor crossed tenant")
	}
	if _, err := f.service.PrepareTestPayment(context.Background(), f.tenant, "deposit"); err == nil {
		t.Fatal("test preparation permitted after activation")
	}
	f.network.change(func(n *squareNetwork) { deposit["updated_at"] = start.Add(-time.Second) })
	if _, err := f.service.PreparePayment(context.Background(), f.tenant, "deposit"); err == nil {
		t.Fatal("old canonical response returned contacts")
	}
	if !f.facts(t, "deposit").CompletedAt.Equal(start) {
		t.Fatal("old observation changed facts")
	}
	checkSafe(t, f.logs.Text())
}

func TestSquareCustomerWaitingDeadlineOutageAndLaterReconsideration(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	f.activate(t)
	f.clock.Advance(time.Second)
	completed := f.clock.Now()
	missing := squarePayment("missing", "location-a", completed, "")
	empty := squarePayment("empty", "location-a", completed, "empty-customer")
	outage := squarePayment("outage", "location-a", completed, "absent-profile")
	f.network.change(func(n *squareNetwork) {
		n.customers["empty-customer"] = map[string]any{"email_address": " "}
		n.payments = []map[string]any{missing, empty, outage}
	})
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("missing provider profile treated as empty success")
	}
	expectOutcome(t, f.facts(t, "missing"), "waiting_customer", "customer_not_linked")
	expectOutcome(t, f.facts(t, "empty"), "waiting_customer", "no_usable_customer_identifier")
	expectOutcome(t, f.facts(t, "outage"), "pending", "customer_lookup_pending")
	f.clock.Advance(7*24*time.Hour - time.Second)
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("outage disappeared")
	}
	expectOutcome(t, f.facts(t, "missing"), "waiting_customer", "customer_not_linked")
	f.clock.Advance(time.Second)
	f.reconstruct()
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("outage at cutoff disappeared")
	}
	expectOutcome(t, f.facts(t, "missing"), "unmatched", "customer_not_linked")
	expectOutcome(t, f.facts(t, "empty"), "unmatched", "no_usable_customer_identifier")
	expectOutcome(t, f.facts(t, "outage"), "pending", "customer_lookup_pending")
	f.network.change(func(n *squareNetwork) {
		n.customers["absent-profile"] = map[string]any{}
		missing["updated_at"] = f.clock.Now()
		missing["customer_id"] = "customer-a"
	})
	f.sync(t)
	expectOutcome(t, f.facts(t, "missing"), "eligible", "")
	expectOutcome(t, f.facts(t, "outage"), "unmatched", "no_usable_customer_identifier")
	f.clock.Advance(time.Hour)
	before := len(f.network.seen())
	f.sync(t)
	for _, r := range f.network.seen()[before:] {
		if r.Path == "/v2/payments/outage" || r.Path == "/v2/payments/empty" {
			t.Fatal("unmatched received routine recheck")
		}
	}
}

func TestSquareHourlyRecheckSeesCustomerOnlyUpdateAndRetrievalFailure(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	f.activate(t)
	f.clock.Advance(time.Second)
	payment := squarePayment("customer-change", "location-a", f.clock.Now(), "empty")
	f.network.change(func(n *squareNetwork) {
		n.customers["empty"] = map[string]any{}
		n.payments = []map[string]any{payment}
	})
	f.sync(t)
	f.clock.Advance(time.Hour)
	f.sync(t)
	f.clock.Advance(time.Hour)
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/payments/customer-change" {
				w.WriteHeader(503)
				_, _ = io.WriteString(w, `{}`)
				return true
			}
			return false
		}
	})
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("GetPayment outage ignored")
	}
	expectOutcome(t, f.facts(t, "customer-change"), "pending", "customer_lookup_pending")
	f.network.change(func(n *squareNetwork) {
		n.override = nil
		n.customers["empty"] = map[string]any{"phone_number": "+15555550999"}
	})
	f.sync(t)
	expectOutcome(t, f.facts(t, "customer-change"), "eligible", "")
}

func TestSquareStalePollDoesNotSuppressRequiredCustomerRecheck(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	f.activate(t)
	f.clock.Advance(time.Second)
	old := squarePayment("stale-list", "location-a", f.clock.Now(), "empty")
	current := squarePayment("stale-list", "location-a", f.clock.Now(), "empty")
	f.network.change(func(n *squareNetwork) {
		n.payments = []map[string]any{current}
		n.customers["empty"] = map[string]any{}
	})
	f.sync(t)
	f.clock.Advance(time.Hour)
	f.network.change(func(n *squareNetwork) { current["updated_at"] = f.clock.Now(); delete(n.customers, "empty") })
	if _, err := f.service.PreparePayment(context.Background(), f.tenant, "stale-list"); err == nil {
		t.Fatal("lookup outage ignored")
	}
	expectOutcome(t, f.facts(t, "stale-list"), "pending", "customer_lookup_pending")
	f.network.change(func(n *squareNetwork) {
		n.customers["empty"] = map[string]any{"email_address": "now-present@example.test"}
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/payments" {
				_ = json.NewEncoder(w).Encode(map[string]any{"payments": []any{old}})
				return true
			}
			return false
		}
	})
	f.sync(t)
	expectOutcome(t, f.facts(t, "stale-list"), "eligible", "")
}

func TestSquareNoncompletedPaymentsAndOutOfScopeLookupFailure(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	testPayment := squarePayment("test-only", "location-a", f.clock.Now(), "customer-a")
	f.addPayment(testPayment)
	if _, err := f.service.PrepareTestPayment(context.Background(), f.tenant, "test-only"); err != nil {
		t.Fatal(err)
	}
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/payments/test-only" {
				w.WriteHeader(503)
				_, _ = io.WriteString(w, `{}`)
				return true
			}
			return false
		}
	})
	if _, err := f.service.PreparePayment(context.Background(), f.tenant, "test-only"); err == nil {
		t.Fatal("lookup failure ignored")
	}
	expectOutcome(t, f.facts(t, "test-only"), "ignored", "tracking_inactive")
	f.network.change(func(n *squareNetwork) { n.override = nil })
	f.activate(t)
	f.clock.Advance(time.Second)
	for _, status := range []string{"APPROVED", "PENDING", "CANCELED", "FAILED"} {
		p := squarePayment(status, "location-a", f.clock.Now(), "customer-a")
		p["status"] = status
		f.addPayment(p)
	}
	f.sync(t)
	for _, status := range []string{"APPROVED", "PENDING", "CANCELED", "FAILED"} {
		if _, err := f.service.GetPayment(context.Background(), f.tenant, status); err == nil {
			t.Fatalf("noncompleted %s became durable candidate", status)
		}
	}
	completed := squarePayment("completed-later", "location-a", f.clock.Now(), "customer-a")
	f.addPayment(completed)
	f.sync(t)
	f.clock.Advance(time.Second)
	f.network.change(func(n *squareNetwork) { completed["updated_at"] = f.clock.Now(); completed["status"] = "FAILED" })
	f.sync(t)
	expectOutcome(t, f.facts(t, "completed-later"), "ignored", "payment_not_completed")
}
