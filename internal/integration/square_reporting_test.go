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

func TestSquareReportingCollectionRechecksContactsWithoutPublishingPayments(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	f.clock.Advance(time.Hour)
	at := f.clock.Now().Add(-time.Minute)
	payment := squarePayment("history", "location-a", at, "customer-a")
	payment["created_at"] = at.Add(-24 * time.Hour).Format(time.RFC3339Nano)
	payment["total_money"] = map[string]any{"amount": 1200, "currency": "USD"}
	payment["source_type"] = "CARD"
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/payments" {
				if r.URL.Query().Get("cursor") == "" {
					_ = json.NewEncoder(w).Encode(map[string]any{"payments": []any{payment}, "cursor": "next"})
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{"payments": []any{payment}})
				}
				return true
			}
			return false
		}
	})
	query := service.SquareReportingQuery{Upper: f.clock.Now()}
	batch, err := f.service.CollectReporting(context.Background(), f.tenant, query)
	if err != nil || len(batch.Payments) != 1 || len(batch.Contacts) != 1 || *batch.Payments[0].TotalMoney.Amount != 1200 {
		t.Fatalf("collect: %v", err)
	}
	page, err := f.service.ListPayments(context.Background(), f.tenant, service.SquarePaymentQuery{})
	if err != nil || len(page.Payments) != 0 {
		t.Fatal("collection published historical payment")
	}
	state, err := f.status.Get(context.Background(), f.tenant)
	if err != nil || state.Tracking.StartedAt != nil || state.Square.LastSyncedAt != nil {
		t.Fatal("reporting collection changed tracking or checkpoint")
	}
	f.reconstruct()
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			switch r.URL.Path {
			case "/v2/payments":
				io.WriteString(w, `{}`)
				return true
			case "/v2/customers/customer-a":
				io.WriteString(w, `{"customer":{}}`)
				return true
			}
			return false
		}
	})
	since := at
	query.UpdatedSince = &since
	query.KnownLocations = batch.Locations
	query.CustomerIDs = []string{"customer-a"}
	batch, err = f.service.CollectReporting(context.Background(), f.tenant, query)
	if err != nil || len(batch.Contacts) != 1 || batch.Contacts["customer-a"].Email() != "" {
		t.Fatal("unchanged payment's cleared contact was not rechecked")
	}
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/payments" {
				io.WriteString(w, `{"payments":[],"cursor":"loop"}`)
				return true
			}
			return false
		}
	})
	if batch, err := f.service.CollectReporting(context.Background(), f.tenant, query); err == nil || len(batch.Contacts) != 0 || len(batch.Payments) != 0 {
		t.Fatal("failed collection returned partial evidence")
	}
}
