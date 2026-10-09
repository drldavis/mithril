package meta_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestMetaTestLeadPaginationWithoutPaidAd(t *testing.T) {
	calls := 0
	c, _ := reportingClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer page-token" {
			t.Error("unexpected provider request")
		}
		switch r.URL.Path {
		case "/v25.0/321/leadgen_forms":
			fmt.Fprint(w, `{"data":[{"id":"654"},{"id":"654"}]}`)
		case "/v25.0/654":
			fmt.Fprint(w, `{"id":"654","page":{"id":"321"}}`)
		case "/v25.0/654/test_leads":
			calls++
			if r.URL.Query().Get("after") == "" {
				fmt.Fprintf(w, `{"data":[],"paging":{"next":"http://%s/v25.0/654/test_leads?after=second"}}`, r.Host)
			} else {
				fmt.Fprint(w, `{"data":[{"id":"100","form_id":"654","created_time":"2026-10-07T12:00:00Z","field_data":[{"name":"email","values":["test@example.test"]}]}]}`)
			}
		default:
			t.Error("unexpected endpoint")
			w.WriteHeader(404)
		}
	})
	forms, err := c.ListLeadForms(context.Background(), "page-token", "321")
	if err != nil || len(forms) != 1 {
		t.Fatalf("forms %v %v", forms, err)
	}
	leads, err := c.ListTestLeads(context.Background(), "page-token", "321", "654", time.Date(2026, 10, 7, 13, 0, 0, 0, time.UTC))
	if err != nil || len(leads) != 1 || leads[0].Contact.Email != "test@example.test" || leads[0].AdID != "" || calls != 2 {
		t.Fatalf("test lead retrieval failed: %v", err)
	}
}

func TestMetaTestLeadsRejectWrongSourceAndPartialData(t *testing.T) {
	for _, tc := range []struct{ name, form, leads string }{
		{"wrong page", `{"id":"654","page":{"id":"999"}}`, `{"data":[]}`},
		{"wrong form", `{"id":"655","page":{"id":"321"}}`, `{"data":[]}`},
		{"wrong lead form", `{"id":"654","page":{"id":"321"}}`, `{"data":[{"id":"100","form_id":"655","created_time":"2026-10-07T12:00:00Z"}]}`},
		{"conflicting duplicate", `{"id":"654","page":{"id":"321"}}`, `{"data":[{"id":"100","form_id":"654","created_time":"2026-10-07T12:00:00Z"},{"id":"100","form_id":"654","created_time":"2026-10-07T11:00:00Z"}]}`},
		{"future", `{"id":"654","page":{"id":"321"}}`, `{"data":[{"id":"100","form_id":"654","created_time":"2026-10-08T12:00:00Z"}]}`},
		{"unsafe page", `{"id":"654","page":{"id":"321"}}`, `{"data":[],"paging":{"next":"https://outside.example/test_leads?after=x"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := reportingClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v25.0/654" {
					fmt.Fprint(w, tc.form)
				} else {
					fmt.Fprint(w, tc.leads)
				}
			})
			rows, err := c.ListTestLeads(context.Background(), "page-token", "321", "654", time.Date(2026, 10, 7, 13, 0, 0, 0, time.UTC))
			if err == nil || rows != nil {
				t.Fatal("invalid collection exposed success")
			}
		})
	}
}
