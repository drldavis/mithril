package integration_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
)

func TestMetaReportingFormSpendRevisionsAndHistoryNote(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 20000)
	original := f.boundary.override
	f.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v25.0/act_123/ads":
			rows := []any{}
			for _, id := range []string{"456", "457", "458"} {
				link := map[string]any{"link": "https://business.example/offer"}
				if id != "458" {
					link["call_to_action"] = map[string]any{"value": map[string]any{"lead_gen_form_id": "654"}}
				}
				if id == "456" {
					link["child_attachments"] = []any{map[string]any{"call_to_action": map[string]any{"value": map[string]any{"lead_gen_form_id": "655"}}}}
				}
				rows = append(rows, map[string]any{"id": id, "account_id": "123", "created_time": f.leadTime.Add(-24 * time.Hour), "updated_time": f.leadTime.Add(time.Hour), "creative": map[string]any{"id": "789", "object_story_spec": map[string]any{"page_id": "321", "link_data": link}}})
			}
			writeMetaJSON(w, map[string]any{"data": rows})
			return true
		case "/v25.0/457/leads":
			writeMetaJSON(w, map[string]any{"data": []any{}})
			return true
		}
		return original(w, r)
	})
	day := f.leadTime.In(mustReportingZone(t)).Format(time.DateOnly)
	spend := func(id, amount string) map[string]any {
		return map[string]any{"ad_id": id, "date_start": day, "date_stop": day, "spend": amount, "account_currency": "USD"}
	}
	// The old submission names a different form from today's creative. Its own
	// source fields still prove a paid form submission; the report discloses history assumptions.
	f.leads[0]["form_id"] = "653"
	f.spend = []map[string]any{spend("456", "100.00"), spend("457", "25.00"), spend("458", "1000.00")}
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	got := f.get(t)
	if got.Spend.AmountMinor != 12500 || *got.VerifiedLeadCount != 1 || *got.ConvertedLeadCount != 1 || got.MatchedGrossRevenue.AmountMinor != 20000 {
		t.Fatalf("wrong form-ad totals: spend=%+v revenue=%+v", got.Spend, got.MatchedGrossRevenue)
	}
	if len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "current form settings") || !strings.Contains(got.Notes[0], "Past changes") {
		t.Fatal("historical assumption was not disclosed")
	}
	f.square.clock.Advance(time.Hour)
	f.spend = []map[string]any{spend("456", "120.00"), spend("458", "1000.00")}
	for range 2 {
		if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
			t.Fatal(err)
		}
	}
	f.report = service.NewLeadReportService(store.NewReportingStore(f.square.pool), f.square.clock.Now)
	revised := f.get(t)
	if revised.Spend.AmountMinor != 12000 || len(revised.Notes) != 1 {
		t.Fatal("revised and disappeared spend was not replaced durably")
	}
	// A later-page failure must preserve both spend and conversion snapshot.
	previous := f.boundary.override
	f.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/act_123/insights" {
			if r.URL.Query().Get("after") != "" {
				w.WriteHeader(503)
				writeMetaJSON(w, map[string]any{"error": map[string]int{"code": 4}})
				return true
			}
			writeMetaJSON(w, map[string]any{"data": []any{spend("456", "999.00")}, "paging": map[string]any{"next": f.boundary.server.URL + r.URL.Path + "?after=next"}})
			return true
		}
		return previous(w, r)
	})
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err == nil {
		t.Fatal("partial spend pagination published")
	}
	stale := f.get(t)
	if stale.Spend.AmountMinor != 12000 || stale.SpendAvailability.Status != "stale" || !stale.AsOf.Equal(*revised.AsOf) || len(stale.Notes) != 1 {
		t.Fatal("failed refresh replaced saved results or dropped note")
	}
}
