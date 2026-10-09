package integration_test

import (
	"context"
	"github.com/drldavis/mithril/internal/service"
	"math"
	"testing"
	"time"
)

func TestMetaReportingTransitiveConflictAndNames(t *testing.T) {
	for _, name := range []string{"transitive", "name"} {
		t.Run(name, func(t *testing.T) {
			f := newReportingFixture(t)
			f.payments(t, 2000)
			if name == "name" {
				fields := f.leads[0]["field_data"].([]any)
				f.leads[0]["field_data"] = append(fields, map[string]any{"name": "full_name", "values": []string{"Alice Smith"}})
				f.square.network.change(func(n *squareNetwork) {
					n.customers["customer-a"]["given_name"] = "Bob"
					n.customers["customer-a"]["family_name"] = "Smith"
				})
			} else {
				f.leads = append(f.leads, reportingLead("101", f.leadTime, "other@example.test"))
				fields := f.leads[1]["field_data"].([]any)
				f.leads[1]["field_data"] = append(fields, map[string]any{"name": "phone_number", "values": []string{"+15555550123"}})
			}
			if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
				t.Fatal(err)
			}
			got := f.get(t)
			if *got.VerifiedLeadCount != 0 || got.UnverifiedSubmissionReasons["identity_conflict"] != int64(len(f.leads)) {
				t.Fatal("conflicting connected group was split into guessed people")
			}
		})
	}
}

func TestMetaReportingCorrectedIdentityRemovesLaterCohort(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	second := f.leadTime.Add(24 * time.Hour)
	f.leads = append(f.leads, reportingLead("101", second, "second@example.test"))
	day := second.In(mustReportingZone(t)).Format(time.DateOnly)
	query := service.LeadReportQuery{StartDate: day, EndDate: day}
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	before, err := f.report.Get(context.Background(), f.square.tenant, query)
	if err != nil {
		t.Fatal(err)
	}
	if *before.VerifiedLeadCount != 1 {
		t.Fatal("initial second cohort missing")
	}
	f.leads[1] = reportingLead("101", second, "private@example.test")
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	after, err := f.report.Get(context.Background(), f.square.tenant, query)
	if err != nil {
		t.Fatal(err)
	}
	if *after.VerifiedLeadCount != 0 || *f.get(t).VerifiedLeadCount != 1 {
		t.Fatal("merged person remained in later cohort")
	}
}

func TestMetaReportingMoneyOverflowPreservesSnapshot(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	before := f.get(t)
	f.payments(t, math.MaxInt64, 1)
	f.square.clock.Advance(time.Hour)
	f.square.network.change(func(n *squareNetwork) {
		for _, p := range n.payments {
			p["updated_at"] = f.square.clock.Now().Truncate(time.Second)
		}
	})
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err == nil {
		t.Fatal("money overflow accepted")
	}
	if got := f.get(t); got.MatchedGrossRevenue.AmountMinor != 2000 || !got.AsOf.Equal(*before.AsOf) {
		t.Fatal("overflow replaced last successful numbers")
	}
}

func TestMetaReportingDSTTransitionsUseOriginalInstants(t *testing.T) {
	for _, pair := range [][2]string{{"2026-03-08T08:59:59Z", "2026-03-08T09:00:00Z"}, {"2026-11-01T07:30:00Z", "2026-11-01T08:30:00Z"}} {
		t.Run(pair[0], func(t *testing.T) {
			lead, _ := time.Parse(time.RFC3339, pair[0])
			paid, _ := time.Parse(time.RFC3339, pair[1])
			f := newReportingFixture(t, paid.Add(24*time.Hour))
			f.leadTime = lead
			f.leads = []map[string]any{reportingLead("100", lead, "private@example.test")}
			f.payments(t, 2000)
			f.square.network.change(func(n *squareNetwork) {
				p := n.payments[0]
				p["created_at"] = lead.Add(-time.Minute)
				p["updated_at"] = paid
				p["card_details"] = map[string]any{"card_payment_timeline": map[string]any{"captured_at": paid}}
			})
			if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
				t.Fatal(err)
			}
			if got := f.get(t); *got.ConvertedLeadCount != 1 || got.MatchedGrossRevenue.AmountMinor != 2000 {
				t.Fatal("DST wall-clock boundary changed payment ordering")
			}
		})
	}
}
