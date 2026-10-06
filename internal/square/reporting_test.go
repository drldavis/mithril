package square_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestSquareReportingHistoryAndIncrementalRead(t *testing.T) {
	upper := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	lower := upper.Add(-time.Hour)
	for _, incremental := range []bool{false, true} {
		c := client(t, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("location_id") != "loc" || q.Get("begin_time") != "1970-01-01T00:00:00Z" || q.Get("end_time") != upper.Format(time.RFC3339Nano) || q.Get("cursor") != "next" {
				t.Error("missing history bounds")
			}
			if incremental && (q.Get("updated_at_begin_time") != lower.Format(time.RFC3339Nano) || q.Get("sort_field") != "UPDATED_AT") {
				t.Error("missing incremental bounds")
			}
			fmt.Fprint(w, `{"payments":[{"id":"payment","location_id":"loc","status":"COMPLETED","source_type":"CARD","created_at":"2025-01-01T00:00:00Z","updated_at":"2026-10-05T23:30:00Z","amount_money":{"amount":1000,"currency":"USD"},"total_money":{"amount":1200,"currency":"USD"},"card_details":{"card_payment_timeline":{"captured_at":"2025-01-01T00:01:00Z"}}}],"cursor":"last"}`)
		}, nil)
		var since *time.Time
		if incremental {
			since = &lower
		}
		page, err := c.ReportingPayments(context.Background(), "token", "loc", since, upper, "next")
		if err != nil || len(page.Payments) != 1 || *page.Payments[0].TotalMoney.Amount != 1200 || page.Payments[0].ReportingTimingBasis() != "card_capture" || page.Cursor != "last" {
			t.Fatalf("reporting payment: %v", err)
		}
	}
}
func TestSquareReportingRejectsMissingGrossWithoutChangingOrdinaryRead(t *testing.T) {
	upper := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"payments":[{"id":"payment","location_id":"loc","status":"COMPLETED","created_at":"2026-10-05T00:00:00Z","updated_at":"2026-10-05T00:00:00Z","amount_money":{"amount":1000,"currency":"USD"}}]}`)
	}, nil)
	if _, err := c.ReportingPayments(context.Background(), "token", "loc", nil, upper, ""); err == nil {
		t.Fatal("missing gross treated as zero")
	}
	if _, err := c.Payments(context.Background(), "token", "loc", upper.Add(-48*time.Hour), upper, ""); err != nil {
		t.Fatalf("existing reader broke: %v", err)
	}
}
func TestSquareReportingUnknownTimingAndClearedContact(t *testing.T) {
	upper := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/customers/customer" {
			fmt.Fprint(w, `{"customer":{}}`)
			return
		}
		fmt.Fprint(w, `{"payments":[{"id":"payment","location_id":"loc","status":"COMPLETED","source_type":"CARD","offline_payment_details":{"client_created_at":"2026-09-01T00:00:00Z"},"created_at":"2026-10-05T00:00:00Z","updated_at":"2026-10-05T00:00:00Z","amount_money":{"amount":1000,"currency":"USD"},"total_money":{"amount":1000,"currency":"USD"}}]}`)
	}, nil)
	page, err := c.ReportingPayments(context.Background(), "token", "loc", nil, upper, "")
	if err != nil || page.Payments[0].ReportingTimingBasis() != "unknown" {
		t.Fatal("offline payment acquired invented timing")
	}
	contact, err := c.Customer(context.Background(), "token", "customer")
	if err != nil || contact.Email() != "" || contact.Phone() != "" {
		t.Fatal("cleared contact not represented")
	}
}

func TestSquareReportingEmptyObjectsAndCursorOnlyPages(t *testing.T) {
	for _, body := range []string{`{}`, `{"cursor":"next"}`} {
		c := client(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }, nil)
		page, err := c.ReportingPayments(context.Background(), "token", "loc", nil, time.Now(), "")
		if err != nil || len(page.Payments) != 0 {
			t.Fatalf("documented empty list rejected: %v", err)
		}
		if body != `{}` && page.Cursor != "next" {
			t.Fatal("empty page lost successor cursor")
		}
	}
	c := client(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `null`) }, nil)
	if _, err := c.ReportingPayments(context.Background(), "token", "loc", nil, time.Now(), ""); err == nil {
		t.Fatal("null response accepted as complete empty object")
	}
}

func TestSquareReportingOfflineFlagDoesNotRequireDetails(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"payments":[{"id":"offline","location_id":"loc","status":"COMPLETED","source_type":"CARD","is_offline_payment":true,"created_at":"2026-10-05T00:00:00Z","updated_at":"2026-10-05T01:00:00Z","amount_money":{"amount":1000,"currency":"USD"},"total_money":{"amount":1000,"currency":"USD"},"card_details":{"card_payment_timeline":{"captured_at":"2026-10-05T00:30:00Z"}}}]}`)
	}, nil)
	page, err := c.ReportingPayments(context.Background(), "token", "loc", nil, time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC), "")
	if err != nil || len(page.Payments) != 1 || page.Payments[0].ReportingTimingBasis() != "unknown" {
		t.Fatal("offline flag did not preserve timing uncertainty")
	}
}
