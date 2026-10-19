package meta_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/meta"
)

func reportingClient(t *testing.T, handler http.HandlerFunc) (*meta.Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return meta.NewClientWithHTTP(meta.Config{AppSecret: "secret"}, server.Client().Transport, server.URL+"/v25.0"), server
}
func TestMetaReportingSpendPaginationAndMoney(t *testing.T) {
	for _, tc := range []struct {
		currency, amount string
		want             int64
	}{{"USD", "103.25", 10325}, {"JPY", "103.00", 103}, {"KWD", "1.234", 1234}} {
		t.Run(tc.currency, func(t *testing.T) {
			calls := 0
			c, _ := reportingClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				q := r.URL.Query()
				if q.Get("level") != "ad" || q.Get("time_increment") != "1" || q.Get("action_attribution_windows") != "" || r.Header.Get("Authorization") != "Bearer token" {
					t.Error("incorrect Insights request")
				}
				switch q.Get("after") {
				case "":
					fmt.Fprintf(w, `{"data":[],"paging":{"next":"http://%s/v25.0/act_123/insights?after=second"}}`, r.Host)
				default:
					fmt.Fprintf(w, `{"data":[{"ad_id":"456","date_start":"2026-09-01","date_stop":"2026-09-01","spend":%q,"account_currency":%q}]}`, tc.amount, tc.currency)
				}
			})
			rows, err := c.ListDailyAdSpend(context.Background(), "token", "act_123", "2026-09-01", "2026-09-30")
			if err != nil || len(rows) != 1 || rows[0].AmountMinor != tc.want || calls != 2 {
				t.Fatalf("spend = %v, %v; calls %d", rows, err, calls)
			}
		})
	}
}
func TestMetaReportingRejectsPartialOrMalformedSpend(t *testing.T) {
	for _, body := range []string{
		`{}`, `{"data":null}`, `{"data":[],"paging":{"next":"https://attacker.test/collect?after=x"}}`,
		`{"data":[{"ad_id":"456","date_start":"2026-09-01","date_stop":"2026-09-01","account_currency":"USD"}]}`,
		`{"data":[{"ad_id":"456","date_start":"2026-09-01","date_stop":"2026-09-01","spend":"1.001","account_currency":"USD"}]}`,
		`{"data":[{"ad_id":"456","date_start":"2026-09-01","date_stop":"2026-09-01","spend":"9223372036854775808","account_currency":"JPY"}]}`,
	} {
		c, _ := reportingClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
		if rows, err := c.ListDailyAdSpend(context.Background(), "token", "act_123", "2026-09-01", "2026-09-30"); err == nil || rows != nil {
			t.Fatal("invalid response exposed success")
		}
	}
	c, _ := reportingClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":[],"paging":{"next":"http://%s/v25.0/act_123/insights?after=repeat"}}`, r.Host)
	})
	if _, err := c.ListDailyAdSpend(context.Background(), "token", "act_123", "2026-09-01", "2026-09-30"); err == nil {
		t.Fatal("repeated cursor accepted")
	}
}
func TestMetaReportingReadsInactiveFormAdsWithoutLeads(t *testing.T) {
	c, _ := reportingClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Query().Get("effective_status"), "ARCHIVED") {
			t.Error("missing inactive inventory")
		}
		fmt.Fprint(w, `{"data":[{"id":"456","account_id":"123","created_time":"2026-09-01T00:00:00+0000","updated_time":"2026-09-02T00:00:00+0000","creative":{"id":"789","object_story_spec":{"page_id":"321","video_data":{"call_to_action":{"value":{"lead_gen_form_id":"654"}}}}}}]}`)
	})
	rows, err := c.ListAdsAndCreatives(context.Background(), "token", "act_123")
	if err != nil || len(rows) != 1 || len(rows[0].FormIDs) != 1 || rows[0].FormIDs[0] != "654" {
		t.Fatalf("inventory: %v %v", rows, err)
	}
}
func TestMetaReportingLeadPaginationSourceAndMinimalFields(t *testing.T) {
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	c, _ := reportingClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("filtering") == "" {
			t.Error("missing lead bounds")
		}
		fmt.Fprint(w, `{"data":[{"id":"1","ad_id":"456","form_id":"654","created_time":"2026-09-01T01:00:00+0000","is_organic":false,"field_data":[{"name":"email","values":["lead@example.test"]},{"name":"full_name","values":["Jamie"]},{"name":"private_question","values":["discard"]}]},{"id":"2","created_time":"2026-09-01T02:00:00Z","is_organic":true}]}`)
	})
	rows, err := c.ListAdLeads(context.Background(), "page-token", "456", start, start.AddDate(0, 0, 1))
	if err != nil || len(rows) != 2 || rows[0].Contact.Email != "lead@example.test" || rows[0].Organic == nil || *rows[0].Organic || rows[1].AdID != "" {
		t.Fatalf("lead result: %v %v", rows, err)
	}
	if strings.Contains(fmt.Sprintf("%+v", rows), "lead@example.test") {
		t.Fatal("contact leaked via formatting")
	}
}
func TestMetaReportingPageGrantsAreAtomicAndRedacted(t *testing.T) {
	c, _ := reportingClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("after") == "" {
			fmt.Fprintf(w, `{"data":[{"id":"321","access_token":"private-page"}],"paging":{"next":"http://%s/v25.0/789/accounts?after=next"}}`, r.Host)
			return
		}
		w.WriteHeader(403)
		fmt.Fprint(w, `{"error":{"code":200}}`)
	})
	if rows, err := c.PageGrants(context.Background(), "token", "789"); err != meta.ErrPermission || rows != nil {
		t.Fatal("partial grants published")
	}
	grant := meta.PageGrant{PageID: "321", AccessToken: "private-page"}
	if strings.Contains(fmt.Sprintf("%+v", grant), "private-page") {
		t.Fatal("grant leaked")
	}
	data, _ := json.Marshal(grant)
	if !strings.Contains(string(data), "private-page") {
		t.Fatal("grant cannot be encrypted by vault")
	}
}

func TestMetaReportingLeadsAndAdsFollowEveryPageOrFailAtomically(t *testing.T) {
	for _, resource := range []string{"leads", "ads"} {
		for _, failLast := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/failure=%v", resource, failLast), func(t *testing.T) {
				c, _ := reportingClient(t, func(w http.ResponseWriter, r *http.Request) {
					after := r.URL.Query().Get("after")
					if after == "last" && failLast {
						w.WriteHeader(403)
						fmt.Fprint(w, `{"error":{"code":200}}`)
						return
					}
					data := `[]`
					if after != "middle" {
						if resource == "leads" {
							data = `[{"id":"1","ad_id":"456","form_id":"654","created_time":"2026-09-01T01:00:00Z","is_organic":false}]`
						} else {
							data = `[{"id":"456","account_id":"123","created_time":"2026-09-01T00:00:00Z","updated_time":"2026-09-01T00:00:00Z"}]`
						}
					}
					if after == "last" {
						fmt.Fprintf(w, `{"data":%s}`, data)
						return
					}
					next := "middle"
					if after == "middle" {
						next = "last"
					}
					fmt.Fprintf(w, `{"data":%s,"paging":{"next":"http://%s%s?after=%s"}}`, data, r.Host, r.URL.Path, next)
				})
				var count int
				var err error
				if resource == "leads" {
					start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
					rows, e := c.ListAdLeads(context.Background(), "token", "456", start, start.AddDate(0, 0, 1))
					count, err = len(rows), e
				} else {
					rows, e := c.ListAdsAndCreatives(context.Background(), "token", "act_123")
					count, err = len(rows), e
				}
				if failLast {
					if err == nil || count != 0 {
						t.Fatal("partial provider read exposed success")
					}
				} else if err != nil || count != 1 {
					t.Fatalf("paged duplicate not handled: %d %v", count, err)
				}
			})
		}
	}
}
