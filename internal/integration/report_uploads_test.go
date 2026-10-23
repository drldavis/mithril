package integration_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

type uploadFixture struct {
	square  *squareFixture
	imports *service.ReportImportService
	refresh *service.UploadedLeadRefreshService
	reads   *service.ReportingReadService
}

func newUploadFixture(t *testing.T) *uploadFixture {
	t.Helper()
	s := newSquareFixture(t)
	s.clock.Advance(time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC).Sub(s.clock.Now()))
	s.network.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v2/payments" {
			return false
		}
		s.network.mu.Lock()
		defer s.network.mu.Unlock()
		lower, _ := time.Parse(time.RFC3339Nano, r.URL.Query().Get("updated_at_begin_time"))
		upper, _ := time.Parse(time.RFC3339Nano, r.URL.Query().Get("end_time"))
		rows := []map[string]any{}
		for _, p := range s.network.payments {
			updated := p["updated_at"].(time.Time)
			if p["location_id"] == r.URL.Query().Get("location_id") && !updated.Before(lower) && !updated.After(upper) {
				rows = append(rows, p)
			}
		}
		writeMetaJSON(w, map[string]any{"payments": rows})
		return true
	}
	storage := store.NewReportingStore(s.pool)
	vault := credentials.NewVault(s.keyring)
	return &uploadFixture{s, service.NewReportImportService(storage, vault, s.clock.Now), service.NewUploadedLeadRefreshService(storage, vault, s.service, s.clock.Now), service.NewReportingReadService(storage, s.clock.Now)}
}
func (f *uploadFixture) multipart(t *testing.T, endpoint, token string, fields map[string]string, files []service.ReportUploadFile, key string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range files {
		part, err := writer.CreateFormFile("files", file.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(file.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", endpoint, &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Idempotency-Key", key)
	response := httptest.NewRecorder()
	f.square.router.ServeHTTP(response, request)
	checkSafe(t, response.Body.String())
	return response
}
func leadCSV(rows string) []service.ReportUploadFile {
	return []service.ReportUploadFile{{Name: "leads.csv", Data: []byte("id,created_time,ad_id,form_id,is_organic,email,phone_number,full_name\n" + rows)}}
}
func spendCSV(amount string) []service.ReportUploadFile {
	return []service.ReportUploadFile{{Name: "spend.csv", Data: []byte("Reporting starts,Reporting ends,Account ID,Ad ID,Amount spent (USD)\n2026-09-05,2026-09-05,100,999," + amount + "\n,,0,0,0\n")}}
}
func (f *uploadFixture) preview(t *testing.T, kind string, files []service.ReportUploadFile) service.ReportPreview {
	t.Helper()
	metadata := service.ReportUploadMetadata{Timezone: "America/Denver"}
	for i := range files {
		metadata.Files = append(metadata.Files, service.ReportFileMetadata{Index: i, StartDate: "2026-09-01", EndDate: "2026-09-30"})
	}
	encoded, _ := json.Marshal(metadata)
	r := f.multipart(t, "/api/v1/reporting/imports/preview", f.square.token, map[string]string{"kind": kind, "metadata": string(encoded)}, files, "")
	if r.Code != 200 {
		t.Fatalf("preview: %d %s", r.Code, r.Body)
	}
	var p service.ReportPreview
	if err := json.Unmarshal(r.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}
func (f *uploadFixture) accept(t *testing.T, p service.ReportPreview, files []service.ReportUploadFile, key string) service.ImportAcceptance {
	t.Helper()
	if !p.Ready || p.Token == nil {
		t.Fatalf("not ready: %+v", p)
	}
	r := f.multipart(t, "/api/v1/reporting/imports", f.square.token, map[string]string{"preview_token": *p.Token}, files, key)
	if r.Code != 202 {
		t.Fatalf("accept: %d %s", r.Code, r.Body)
	}
	var a service.ImportAcceptance
	if err := json.Unmarshal(r.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	return a
}
func (f *uploadFixture) importFiles(t *testing.T, kind string, files []service.ReportUploadFile) service.ImportAcceptance {
	t.Helper()
	p := f.preview(t, kind, files)
	a := f.accept(t, p, files, uuid.NewString())
	if err := f.imports.ProcessPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := f.square.request("GET", "/api/v1/reporting/imports/"+a.ID.String(), "", f.square.token)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"status":"succeeded"`) {
		t.Fatalf("import status: %d %s", r.Code, r.Body)
	}
	return a
}
func (f *uploadFixture) report(t *testing.T, query string) service.UploadedLeadReport {
	t.Helper()
	r := f.square.request("GET", "/api/v1/dashboard"+query, "", f.square.token)
	if r.Code != 200 {
		t.Fatalf("report: %d %s", r.Code, r.Body)
	}
	var report service.UploadedLeadReport
	if err := json.Unmarshal(r.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	checkSafe(t, r.Body.String())
	return report
}
func (f *uploadFixture) payment(id, email string, amount int64, at time.Time) {
	f.square.network.change(func(n *squareNetwork) {
		n.customers[id] = map[string]any{"email_address": email}
		p := squarePayment(id, "location-a", at, id)
		p["created_at"] = at.Add(-time.Minute)
		p["source_type"] = "CARD"
		p["total_money"] = map[string]any{"amount": amount, "currency": "USD"}
		n.payments = append(n.payments, p)
	})
}
func assertUploadTotals(t *testing.T, r service.UploadedLeadReport, verified, converted, revenue int64) {
	t.Helper()
	if r.Leads.VerifiedCount == nil || *r.Leads.VerifiedCount != verified || r.Leads.ConvertedCount == nil || *r.Leads.ConvertedCount != converted || r.Revenue.Money == nil || r.Revenue.Money.AmountMinor != revenue {
		t.Fatalf("unexpected totals: %+v revenue %+v", r.Leads, r.Revenue)
	}
}

func TestUploadedReportingDurableFlowAndIndependentSpend(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	files := leadCSV("l:123,2026-09-05T12:00:00-06:00,456,f:654,false,private@example.test,,\n")
	p := f.preview(t, "leads", files)
	if !p.Ready || p.Summary.New == nil || *p.Summary.New != 1 {
		t.Fatalf("preview %+v", p)
	}
	before, err := f.reads.Sources(ctx, f.square.tenant)
	if err != nil || before.Timezone != nil || before.Leads.LatestImport != nil {
		t.Fatal("preview published state", before, err)
	}
	f.importFiles(t, "leads", files)
	r := f.report(t, "")
	if r.Leads.VerifiedCount != nil || r.Leads.Reason == nil || *r.Leads.Reason != "square_connection_required" {
		t.Fatalf("missing Square: %+v", r)
	}
	f.square.connect(t)
	f.payment("deposit", "private@example.test", 10000, time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC))
	f.payment("balance", "private@example.test", 20000, time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC))
	f.payment("unrelated", "someone@example.test", 90000, time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC))
	if err = f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
		t.Fatal(err)
	}
	r = f.report(t, "")
	assertUploadTotals(t, r, 1, 1, 30000)
	if r.Spend.Money != nil || r.Spend.Reason == nil || *r.Spend.Reason != "not_uploaded" {
		t.Fatal("spend blocked lead-only report")
	}
	if r.ActualDateRange.StartDate != "2026-09-01" || r.ActualDateRange.EndDate != "2026-09-30" {
		t.Fatalf("range %+v", r.ActualDateRange)
	}
	expectOutcome(t, f.square.facts(t, "deposit"), "reporting_only", "")
	for _, amount := range []string{"42.50", "42.50", "30.00", "0.00"} {
		f.importFiles(t, "spend", spendCSV(amount))
		r = f.report(t, "")
		if r.Spend.Money == nil {
			t.Fatalf("spend unavailable: %+v", r.Spend)
		}
		want := map[string]int64{"42.50": 4250, "30.00": 3000, "0.00": 0}[amount]
		if r.Spend.Money.AmountMinor != want {
			t.Fatalf("spend %d want %d", r.Spend.Money.AmountMinor, want)
		}
	}
	// Ad999 has no lead rows. Its spend still contributes; sparse correction never erases it.
	f.importFiles(t, "spend", spendCSV("42.50"))
	other := spendCSV("5.00")
	other[0].Data = bytes.ReplaceAll(other[0].Data, []byte(",999,"), []byte(",888,"))
	f.importFiles(t, "spend", other)
	r = f.report(t, "")
	if r.Spend.Money.AmountMinor != 4750 {
		t.Fatal("omitted key erased", r.Spend)
	}
	r = f.report(t, "?start_date=2026-08-01&end_date=2026-09-30")
	if r.Leads.VerifiedCount != nil || r.Spend.Money != nil {
		t.Fatal("outside coverage was zero")
	}
	if err = f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
		t.Fatal(err)
	}
	assertUploadTotals(t, f.report(t, ""), 1, 1, 30000)
}

func TestUploadedReportingLeadsCenterMatchesPaymentsAndReimports(t *testing.T) {
	f := newUploadFixture(t)
	data, err := os.ReadFile(filepath.Join("testdata", "report_uploads", "leads-center.csv"))
	if err != nil {
		t.Fatal(err)
	}
	files := []service.ReportUploadFile{{Name: "leads.csv", Data: append([]byte{0xef, 0xbb, 0xbf}, data...)}}
	p := f.preview(t, "leads", files)
	if !p.Ready || p.Summary.New == nil || *p.Summary.New != 3 || *p.Summary.Excluded != 2 {
		t.Fatalf("Leads Center preview: %+v", p)
	}
	f.importFiles(t, "leads", files)
	f.square.connect(t)
	f.payment("phone", "", 10000, time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC))
	f.square.network.change(func(n *squareNetwork) {
		n.customers["phone"] = map[string]any{"phone_number": "+15555550123"}
	})
	f.payment("email", "alex@example.test", 20000, time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC))
	f.payment("organic", "organic@example.test", 30000, time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC))
	f.payment("unknown", "unknown@example.test", 40000, time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC))
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	report := f.report(t, "")
	assertUploadTotals(t, report, 2, 2, 30000)
	if report.Leads.UnverifiedSubmissionCount == nil || *report.Leads.UnverifiedSubmissionCount != 1 {
		t.Fatalf("missing contact should remain unverified: %+v", report.Leads)
	}
	files[0].Name = "leads-again.csv"
	files[0].Data = bytes.ReplaceAll(files[0].Data, []byte("Intake,Unassigned"), []byte("Converted,Kevin"))
	p = f.preview(t, "leads", files)
	if !p.Ready || *p.Summary.New != 0 || *p.Summary.Updated != 0 || *p.Summary.Unchanged != 3 || *p.Summary.Excluded != 2 {
		t.Fatalf("repeat export should be unchanged: %+v", p)
	}
	f.importFiles(t, "leads", files)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	assertUploadTotals(t, f.report(t, ""), 2, 2, 30000)
}

func TestReportUploadValidationAndTenantIsolation(t *testing.T) {
	f := newUploadFixture(t)
	for name, files := range map[string][]service.ReportUploadFile{
		"header-only": leadCSV(""), "bad-id": leadCSV("1e10,2026-09-05T12:00:00Z,456,654,false,x@example.test,,\n"), "bad-time": leadCSV("123,2026-09-05,456,654,false,x@example.test,,\n"), "duplicate-conflict": leadCSV("123,2026-09-05T12:00:00Z,456,654,false,x@example.test,,\n123,2026-09-05T12:00:00Z,456,654,false,y@example.test,,\n"),
	} {
		t.Run(name, func(t *testing.T) {
			p := f.preview(t, "leads", files)
			if p.Ready || p.Token != nil || p.Summary.New != nil {
				t.Fatal("invalid upload ready", p)
			}
		})
	}
	for _, amount := range []string{"-1.00", "1e3", "92233720368547758.08", "NaN"} {
		p := f.preview(t, "spend", spendCSV(amount))
		if p.Ready {
			t.Fatal("invalid amount accepted", amount)
		}
	}
	files := leadCSV("123,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n")
	p := f.preview(t, "leads", files)
	a := f.accept(t, p, files, uuid.NewString())
	r := f.square.request("GET", "/api/v1/reporting/imports/"+a.ID.String(), "", f.square.otherToken)
	if r.Code != 404 {
		t.Fatal("foreign import visible", r.Code)
	}
	r = f.multipart(t, "/api/v1/reporting/imports", f.square.otherToken, map[string]string{"preview_token": *p.Token}, files, uuid.NewString())
	if r.Code != 409 {
		t.Fatal("cross-tenant preview accepted", r.Code)
	}
	if err := f.imports.ProcessPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	other, err := f.reads.Sources(context.Background(), f.square.other)
	if err != nil || len(other.Leads.UploadedPeriods) != 0 || other.Timezone != nil {
		t.Fatal("foreign coverage", other, err)
	}
	r = f.square.request("GET", "/api/v1/reporting/sources", "", "")
	if r.Code != 401 {
		t.Fatal("unauthenticated access", r.Code)
	}
}

func TestReportUploadOriginalEncodingAndExclusions(t *testing.T) {
	f := newUploadFixture(t)
	csv := "id\tcreated_time\tad_id\tform_id\tis_organic\temail\tfull_name\n" + "l:1\t2026-09-05T12:00:00-06:00\t\tf:5\ttrue\tprivate@example.test\tSynthetic\n" + "l:2\t2026-09-06T12:00:00-06:00\t6\tf:5\t\tunknown@example.test\tSynthetic\n" + "l:3\t2026-09-07T12:00:00-06:00\t6\tf:5\tfalse\t\t\"Unicode résumé\"\n"
	encoded := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(csv)) {
		encoded = binary.LittleEndian.AppendUint16(encoded, unit)
	}
	files := []service.ReportUploadFile{{Name: "original.csv", Data: encoded}}
	p := f.preview(t, "leads", files)
	if !p.Ready || *p.Summary.Excluded != 2 || p.Summary.ExcludedByReason["unknown_source"] != 1 {
		t.Fatalf("exclusions %+v", p)
	}
	f.importFiles(t, "leads", files)
	f.square.connect(t)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	r := f.report(t, "")
	assertUploadTotals(t, r, 0, 0, 0)
	if *r.Leads.UnverifiedSubmissionCount != 1 || r.Leads.ConversionRate != nil {
		t.Fatalf("zero/unverified %+v", r.Leads)
	}
}

func TestReportUploadBatchIsAtomic(t *testing.T) {
	f := newUploadFixture(t)
	good := leadCSV("123,2026-09-05T12:00:00Z,456,654,false,x@example.test,,\n")
	bad := leadCSV("broken\n")
	p := f.preview(t, "leads", append(good, bad...))
	if p.Ready || p.Token != nil {
		t.Fatal("partial batch accepted")
	}
	sources, err := f.reads.Sources(context.Background(), f.square.tenant)
	if err != nil || sources.Leads.LatestImport != nil {
		t.Fatal("invalid batch published")
	}
	p = f.preview(t, "leads", append(good, good...))
	if !p.Ready || *p.Summary.New != 1 {
		t.Fatalf("duplicates %+v", p)
	}
}

func TestReportUploadReadErrors(t *testing.T) {
	f := newUploadFixture(t)
	for _, query := range []string{"?start_date=2026-09-01", "?start_date=2026-10-01&end_date=2026-09-01", "?start_date=oops&end_date=2026-09-01"} {
		r := f.square.request("GET", "/api/v1/dashboard"+query, "", f.square.token)
		if r.Code != 400 || !strings.Contains(r.Body.String(), "invalid_date_range") {
			t.Fatalf("invalid range %d %s", r.Code, r.Body)
		}
	}
	r := f.square.request("GET", "/api/v1/reporting/imports/not-uuid", "", f.square.token)
	if r.Code != 400 {
		t.Fatal(r.Code)
	}
}

func TestReportUploadBoundsAndMissingMetadata(t *testing.T) {
	f := newUploadFixture(t)
	files := leadCSV("123,2026-09-05T12:00:00Z,456,654,false,x@example.test,,\n")
	response := f.multipart(t, "/api/v1/reporting/imports/preview", f.square.token, map[string]string{"kind": "leads"}, files, "")
	var p service.ReportPreview
	if err := json.Unmarshal(response.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if response.Code != 200 || p.Ready || len(p.RequiredFields) != 3 || p.Timezone != nil {
		t.Fatalf("missing metadata: %d %+v", response.Code, p)
	}
	for _, test := range []struct {
		name   string
		files  []service.ReportUploadFile
		status int
	}{
		{"file count", []service.ReportUploadFile{files[0], files[0], files[0], files[0], files[0], files[0], files[0], files[0], files[0], files[0], files[0]}, 400},
		{"bytes", []service.ReportUploadFile{{Name: "large.csv", Data: make([]byte, service.ReportUploadMaxBytes+1)}}, 413},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := f.multipart(t, "/api/v1/reporting/imports/preview", f.square.token, map[string]string{"kind": "leads"}, test.files, "")
			if r.Code != test.status {
				t.Fatalf("bound %d want%d", r.Code, test.status)
			}
		})
	}
	large := leadCSV(strings.Repeat("123,2026-09-05T12:00:00Z,456,654,false,x@example.test,,\n", service.ReportUploadMaxRows+1))
	r := f.multipart(t, "/api/v1/reporting/imports/preview", f.square.token, map[string]string{"kind": "leads"}, large, "")
	if r.Code != 413 {
		t.Fatalf("row bound %d", r.Code)
	}
	r = f.square.request("POST", "/api/v1/reporting/imports/preview", "{}", f.square.token)
	if r.Code != 415 {
		t.Fatal("media type", r.Code)
	}
}
func TestReportUploadKnownContextConflicts(t *testing.T) {
	f := newUploadFixture(t)
	f.importFiles(t, "spend", spendCSV("42.50"))
	other := spendCSV("1.00")
	other[0].Data = bytes.ReplaceAll(other[0].Data, []byte(",100,"), []byte(",200,"))
	if p := f.preview(t, "spend", other); p.Ready {
		t.Fatal("mixed account accepted")
	}
	p, err := f.imports.Preview(context.Background(), f.square.tenant, "spend", spendCSV("1.00"), service.ReportUploadMetadata{Timezone: "America/New_York", Files: []service.ReportFileMetadata{{Index: 0, StartDate: "2026-09-01", EndDate: "2026-09-30"}}})
	if err != nil || p.Ready {
		t.Fatal("timezone changed", err)
	}
}

func TestReportUploadExportFixtures(t *testing.T) {
	f := newUploadFixture(t)
	for _, entry := range []struct{ kind, name string }{{"leads", "organic-leads.csv"}, {"spend", "daily-spend.csv"}} {
		data, err := os.ReadFile(filepath.Join("testdata", "report_uploads", entry.name))
		if err != nil {
			t.Fatal(err)
		}
		f.importFiles(t, entry.kind, []service.ReportUploadFile{{Name: entry.name, Data: data}})
	}
	f.square.connect(t)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	r := f.report(t, "")
	assertUploadTotals(t, r, 0, 0, 0)
	if r.Spend.Money == nil || r.Spend.Money.AmountMinor != 4250 {
		t.Fatal("fixture spend", r.Spend)
	}
}

func TestReportUploadsRetainMoreThanOneBatchLimit(t *testing.T) {
	f := newUploadFixture(t)
	for batch := 0; batch < 2; batch++ {
		var rows strings.Builder
		for i := 1; i <= 60000; i++ {
			fmt.Fprintf(&rows, "%d,2026-09-05T12:00:00Z,456,654,false,,,\n", batch*60000+i)
		}
		f.importFiles(t, "leads", leadCSV(rows.String()))
	}
	// The per-file limit must not become a lifetime account limit or block spend.
	f.importFiles(t, "spend", spendCSV("42.50"))
	p := f.preview(t, "leads", leadCSV("120001,2026-09-05T12:00:00Z,456,654,false,,,\n"))
	if !p.Ready || *p.Summary.New != 1 {
		t.Fatal("retained history blocked preview", p.Ready)
	}
	f.square.connect(t)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	r := f.report(t, "")
	assertUploadTotals(t, r, 0, 0, 0)
	if *r.Leads.UnverifiedSubmissionCount != 120000 || r.Spend.Money.AmountMinor != 4250 {
		t.Fatal("retained rows truncated", r.Leads, r.Spend)
	}
}
func TestReportUploadDiagnosticContract(t *testing.T) {
	f := newUploadFixture(t)
	tests := []struct {
		name, kind string
		files      []service.ReportUploadFile
		code       string
	}{
		{"bad date", "leads", leadCSV("1,bad-date,456,654,false,,,\n"), "invalid_date"},
		{"bad identity", "leads", leadCSV("1e6,2026-09-05T12:00:00Z,456,654,false,,,\n"), "invalid_row"},
		{"amount", "spend", spendCSV("-1.00"), "invalid_amount"},
		{"empty", "leads", leadCSV(""), "unsupported_export"},
		{"outside period", "leads", leadCSV("1,2026-08-05T12:00:00Z,456,654,false,,,\n"), "date_range_mismatch"},
	}
	allowed := map[string]bool{"unsupported_export": true, "missing_column": true, "invalid_row": true, "invalid_date": true, "invalid_amount": true, "unsupported_currency": true, "conflicting_record": true, "account_mismatch": true, "timezone_mismatch": true, "date_range_mismatch": true, "missing_contact": true, "unknown_source": true, "test_submission": true, "organic": true}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			p := f.preview(t, test.kind, test.files)
			found := false
			for _, file := range p.Files {
				for _, d := range append(file.Errors, file.Warnings...) {
					if !allowed[d.Code] {
						t.Fatal("undocumented diagnostic", d.Code)
					}
					found = found || d.Code == test.code
				}
			}
			if p.Ready || !found {
				t.Fatalf("missing diagnostic %s: %+v", test.code, p.Files)
			}
		})
	}
}
