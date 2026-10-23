package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/service"
)

const leadsCenterHeaders = "Created,Name,Email,Source,Form,Channel,Stage,Owner,Labels,Phone,Secondary phone number,WhatsApp number\n"

func TestMetaExportParserAcceptsLeadsCenter(t *testing.T) {
	data := "\ufeff" + leadsCenterHeaders +
		"09/05/2026 3:01pm,Jamie Example,,Paid,Ad Form,Phone,Intake,Unassigned,,+15555550123,,\n" +
		"09/06/2026 12:00am,Alex Example,alex@example.test,Paid,Ad Form,Email,Intake,Unassigned,,,,\n" +
		"09/07/2026 12:00pm,No Contact,,Paid,Ad Form,Phone,Intake,Unassigned,,,,\n" +
		"09/08/2026 1:00pm,Organic Example,,Organic,Ad Form,Phone,Intake,Unassigned,,+15555550124,,\n" +
		"09/09/2026 1:00pm,Unknown Example,,,Ad Form,Phone,Intake,Unassigned,,+15555550125,,\n"
	metadata := service.ReportUploadMetadata{Timezone: "America/Denver", Files: []service.ReportFileMetadata{{Index: 0, StartDate: "2026-09-01", EndDate: "2026-09-30"}}}
	preview, payload, err := (service.MetaExportParser{}).Parse("leads", []service.ReportUploadFile{{Name: "leads.csv", Data: []byte(data)}}, metadata, "", "")
	if err != nil || !preview.Ready || preview.Files[0].RowCount != 5 || len(payload.Leads) != 5 {
		t.Fatalf("Leads Center export not accepted: preview=%+v files=%+v err=%v", preview, preview.Files, err)
	}
	sources := map[string]int{}
	for _, lead := range payload.Leads {
		sources[lead.Source]++
		if lead.Contact.Phone == "+15555550123" && !lead.SubmittedAt.Equal(time.Date(2026, 9, 5, 21, 1, 0, 0, time.UTC)) {
			t.Fatalf("local afternoon interpreted incorrectly: %s", lead.SubmittedAt)
		}
		if lead.Contact.Email == "alex@example.test" && !lead.SubmittedAt.Equal(time.Date(2026, 9, 6, 6, 0, 0, 0, time.UTC)) {
			t.Fatalf("local midnight interpreted incorrectly: %s", lead.SubmittedAt)
		}
	}
	if sources["paid_form"] != 3 || sources["organic"] != 1 || sources["unknown"] != 1 {
		t.Fatalf("unexpected source classification: %v", sources)
	}
	warnings := map[string]int{}
	for _, warning := range preview.Files[0].Warnings {
		warnings[warning.Code]++
	}
	if warnings["missing_contact"] != 1 || warnings["organic"] != 1 || warnings["unknown_source"] != 1 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
}

func TestMetaExportParserKeepsLeadsCenterIdentityAcrossPipelineChanges(t *testing.T) {
	data := leadsCenterHeaders + "09/05/2026 3:01pm,Jamie Example,,Paid,Ad Form,Phone,Intake,Unassigned,,+15555550123,,\n"
	metadata := service.ReportUploadMetadata{Timezone: "America/Denver", Files: []service.ReportFileMetadata{{Index: 0, StartDate: "2026-09-01", EndDate: "2026-09-30"}}}
	parser := service.MetaExportParser{}
	first, original, err := parser.Parse("leads", []service.ReportUploadFile{{Name: "leads.csv", Data: []byte(data)}}, metadata, "", "")
	if err != nil || !first.Ready || len(original.Leads) != 1 {
		t.Fatalf("initial export rejected: %+v %v", first.Files, err)
	}
	updated := strings.ReplaceAll(data, "Intake,Unassigned", "Converted,Kevin")
	second, repeated, err := parser.Parse("leads", []service.ReportUploadFile{{Name: "new-export.csv", Data: []byte(updated)}}, metadata, "", "")
	if err != nil || !second.Ready || len(repeated.Leads) != 1 || original.Leads[0].ID == "" || original.Leads[0].ID != repeated.Leads[0].ID {
		t.Fatalf("pipeline changes changed lead identity: %+v %v", second.Files, err)
	}
}

func TestMetaExportParserValidatesLeadsCenter(t *testing.T) {
	for _, test := range []struct {
		name, created, timezone, headers, code string
	}{
		{"invalid timestamp", "bad-date", "America/Denver", leadsCenterHeaders, "invalid_date"},
		{"invalid calendar date", "02/30/2026 3:01pm", "America/Denver", leadsCenterHeaders, "invalid_date"},
		{"outside export period", "08/31/2026 11:13pm", "America/Denver", leadsCenterHeaders, "date_range_mismatch"},
		{"missing timezone", "09/05/2026 3:01pm", "", leadsCenterHeaders, ""},
		{"missing source column", "09/05/2026 3:01pm", "America/Denver", strings.Replace(leadsCenterHeaders, "Source", "Other", 1), "missing_column"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := test.headers + test.created + ",Jamie Example,,Paid,Ad Form,Phone,Intake,Unassigned,,+15555550123,,\n"
			metadata := service.ReportUploadMetadata{Timezone: test.timezone, Files: []service.ReportFileMetadata{{Index: 0, StartDate: "2026-09-01", EndDate: "2026-09-30"}}}
			preview, _, err := (service.MetaExportParser{}).Parse("leads", []service.ReportUploadFile{{Name: "leads.csv", Data: []byte(data)}}, metadata, "", "")
			if err != nil || preview.Ready {
				t.Fatalf("invalid export accepted or failed without diagnostics: %+v %v", preview, err)
			}
			if test.code == "" {
				if len(preview.RequiredFields) != 1 || preview.RequiredFields[0] != "timezone" {
					t.Fatalf("missing timezone not requested: %+v", preview)
				}
				return
			}
			for _, diagnostic := range preview.Files[0].Errors {
				if diagnostic.Code == test.code {
					return
				}
			}
			t.Fatalf("missing %s diagnostic: %+v", test.code, preview.Files)
		})
	}
}

func TestMetaExportParserStillAcceptsInstantForms(t *testing.T) {
	data := "id,created_time,ad_id,form_id,is_organic,email,phone_number,full_name\n123,2026-09-05T12:00:00-06:00,456,654,false,jamie@example.test,,Jamie Example\n"
	metadata := service.ReportUploadMetadata{Timezone: "America/Denver", Files: []service.ReportFileMetadata{{Index: 0, StartDate: "2026-09-01", EndDate: "2026-09-30"}}}
	preview, payload, err := (service.MetaExportParser{}).Parse("leads", []service.ReportUploadFile{{Name: "instant-forms.csv", Data: []byte(data)}}, metadata, "", "")
	if err != nil || !preview.Ready || len(payload.Leads) != 1 || payload.Leads[0].ID != "123" || payload.Leads[0].Source != "paid_form" {
		t.Fatalf("Instant Forms export rejected: %+v %v", preview.Files, err)
	}
}
