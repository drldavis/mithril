package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/drldavis/mithril/internal/store"
)

const ReportParserVersion = 1
const ReportUploadMaxBytes = 25 << 20
const ReportUploadMaxRows = 100000

var ErrReportInput = errors.New("invalid report input")
var ErrReportSize = errors.New("report upload too large")
var ErrReportMedia = errors.New("unsupported report format")
var decimalReportID = regexp.MustCompile(`^[0-9]+$`)
var reportAmount = regexp.MustCompile(`^[0-9]+(?:\.[0-9]{1,2})?$`)

type ReportUploadFile struct {
	Name string
	Data []byte
}
type ReportFileMetadata struct {
	Index     int    `json:"file_index"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}
type ReportUploadMetadata struct {
	Timezone string               `json:"timezone"`
	Files    []ReportFileMetadata `json:"files"`
}
type ReportPreview struct {
	Ready          bool                `json:"ready"`
	Token          *string             `json:"preview_token"`
	ExpiresAt      *time.Time          `json:"expires_at"`
	Kind           string              `json:"kind"`
	Timezone       *string             `json:"timezone"`
	Currency       string              `json:"currency"`
	RequiredFields []string            `json:"required_fields"`
	Files          []store.ImportFile  `json:"files"`
	Summary        store.ImportSummary `json:"summary"`
}
type importedLead struct {
	ID, AdID, FormID, Source string
	SubmittedAt              time.Time
	Contact                  reportingContact
}
type normalizedReportUpload struct {
	Leads         []importedLead
	Spend         []store.ReportingSpend
	MetaAccountID string
}
type MetaExportParser struct{}

func (MetaExportParser) Parse(kind string, files []ReportUploadFile, metadata ReportUploadMetadata, savedTimezone, savedAccount string) (ReportPreview, normalizedReportUpload, error) {
	preview := ReportPreview{Kind: kind, Currency: "USD", RequiredFields: []string{}, Files: []store.ImportFile{}, Summary: store.ImportSummary{ExcludedByReason: map[string]int{}}}
	payload := normalizedReportUpload{Leads: []importedLead{}, Spend: []store.ReportingSpend{}, MetaAccountID: savedAccount}
	if kind != "leads" && kind != "spend" || len(files) < 1 || len(files) > 10 {
		return preview, payload, ErrReportInput
	}
	zone := metadata.Timezone
	if zone == "" {
		zone = savedTimezone
	}
	if zone != "" {
		if _, err := time.LoadLocation(zone); err != nil || zone == "Local" {
			return preview, payload, ErrReportInput
		}
		preview.Timezone = &zone
	} else {
		preview.RequiredFields = append(preview.RequiredFields, "timezone")
	}
	periods := map[int]ReportFileMetadata{}
	for _, m := range metadata.Files {
		if m.Index < 0 || m.Index >= len(files) {
			return preview, payload, ErrReportInput
		}
		if _, ok := periods[m.Index]; ok {
			return preview, payload, ErrReportInput
		}
		periods[m.Index] = m
	}
	totalBytes, totalRows := 0, 0
	leadMap := map[string]importedLead{}
	spendMap := map[string]store.ReportingSpend{}
	for index, file := range files {
		totalBytes += len(file.Data)
		if totalBytes > ReportUploadMaxBytes {
			return preview, payload, ErrReportSize
		}
		filename := path.Base(strings.ReplaceAll(file.Name, `\`, "/"))
		filename = strings.Map(func(r rune) rune {
			if r < 32 || r == 127 {
				return -1
			}
			return r
		}, filename)
		if len([]rune(filename)) > 160 {
			filename = string([]rune(filename)[:160])
		}
		digest := sha256.Sum256(file.Data)
		summary := store.ImportFile{Index: index, Filename: filename, Errors: []store.ImportDiagnostic{}, Warnings: []store.ImportDiagnostic{}, Digest: hex.EncodeToString(digest[:]), SourceIDs: []string{}}
		diagnostic := func(code, message string, row int, column string) {
			if len(summary.Errors) >= 20 {
				return
			}
			d := store.ImportDiagnostic{Code: code, Message: message}
			if row > 0 {
				d.Row = &row
			}
			if column != "" {
				d.Column = &column
			}
			summary.Errors = append(summary.Errors, d)
		}
		if savedTimezone != "" && zone != savedTimezone {
			diagnostic("timezone_mismatch", "Use the saved reporting timezone.", 0, "")
		}
		period := periods[index]
		if period.StartDate == "" && period.EndDate == "" {
			preview.RequiredFields = append(preview.RequiredFields, fmt.Sprintf("files.%d.start_date", index), fmt.Sprintf("files.%d.end_date", index))
		} else if !validUploadedPeriod(period.StartDate, period.EndDate) {
			diagnostic("invalid_date", "Provide the complete export's start and end dates.", 0, "")
		} else {
			summary.StartDate = &period.StartDate
			summary.EndDate = &period.EndDate
			source := "provided"
			summary.PeriodSource = &source
		}
		decoded, err := decodeMetaExport(file.Data)
		if err != nil {
			diagnostic("unsupported_export", "Upload an original UTF-8 or UTF-16 CSV export.", 0, "")
			preview.Files = append(preview.Files, summary)
			continue
		}
		reader := csv.NewReader(strings.NewReader(decoded))
		if strings.Contains(strings.SplitN(decoded, "\n", 2)[0], "\t") {
			reader.Comma = '\t'
		}
		headers, err := reader.Read()
		if err != nil || len(headers) > 256 {
			diagnostic("unsupported_export", "Upload an original Meta CSV export.", 0, "")
			preview.Files = append(preview.Files, summary)
			continue
		}
		columns := map[string]int{}
		for i, h := range headers {
			if _, ok := columns[h]; ok {
				diagnostic("unsupported_export", "The export contains duplicate columns.", 0, "")
			}
			columns[h] = i
		}
		required := []string{"id", "created_time", "ad_id", "form_id", "is_organic"}
		_, leadsCenter := columns["Created"]
		if kind == "leads" && leadsCenter {
			required = []string{"Created", "Name", "Email", "Source", "Form", "Phone"}
		}
		if kind == "spend" {
			required = []string{"Account ID", "Ad ID", "Reporting starts", "Reporting ends", "Amount spent (USD)"}
			for h := range columns {
				if strings.HasPrefix(h, "Amount spent (") && h != "Amount spent (USD)" {
					diagnostic("unsupported_currency", "Only USD exports are supported.", 0, "")
				}
			}
		}
		for _, h := range required {
			if _, ok := columns[h]; !ok {
				diagnostic("missing_column", "Export the required columns using the instructions.", 0, h)
			}
		}
		if len(summary.Errors) > 0 {
			preview.Files = append(preview.Files, summary)
			continue
		}
		sources := map[string]bool{}
		detailRows, summaryRows := 0, 0
		for {
			row, err := reader.Read()
			if err == io.EOF {
				break
			}
			summary.RowCount++
			totalRows++
			if totalRows > ReportUploadMaxRows {
				return preview, payload, ErrReportSize
			}
			if err != nil {
				diagnostic("invalid_row", "The CSV has a malformed row.", summary.RowCount, "")
				break
			}
			get := func(h string) string {
				i, ok := columns[h]
				if !ok {
					return ""
				}
				return strings.TrimSpace(row[i])
			}
			if kind == "leads" {
				var lead importedLead
				var problem *store.ImportDiagnostic
				if leadsCenter {
					lead, problem = parseLeadsCenterLead(get, period, zone)
				} else {
					lead, problem = parseExportLead(get, period, zone)
				}
				if problem != nil {
					diagnostic(problem.Code, problem.Message, summary.RowCount, "")
					continue
				}
				if previous, ok := leadMap[lead.ID]; ok && previous != lead {
					diagnostic("conflicting_record", "Files contain conflicting versions of the same lead.", summary.RowCount, "id")
				} else {
					leadMap[lead.ID] = lead
				}
				if lead.FormID != "" {
					sources[lead.FormID] = true
				}
				warningCode, warningMessage := "", ""
				switch lead.Source {
				case "organic":
					warningCode, warningMessage = "organic", "Organic submissions are excluded."
				case "unknown":
					warningCode, warningMessage = "unknown_source", "Submissions without confirmed paid-ad source are excluded."
				case "paid_form":
					if lead.Contact.Email == "" && lead.Contact.Phone == "" {
						warningCode, warningMessage = "missing_contact", "This submission has no usable email or phone and remains unverified."
					}
				}
				if warningCode != "" && len(summary.Warnings) < 20 {
					rowNumber := summary.RowCount
					summary.Warnings = append(summary.Warnings, store.ImportDiagnostic{Code: warningCode, Message: warningMessage, Row: &rowNumber})
				}
			} else {
				if isExportSummary(get) {
					summaryRows++
					if summaryRows > 1 {
						diagnostic("unsupported_export", "Export daily ad detail with at most one summary row.", summary.RowCount, "")
					}
					continue
				}
				spend, account, problem := parseExportSpend(get, period, payload.MetaAccountID)
				if problem != nil {
					diagnostic(problem.Code, problem.Message, summary.RowCount, "")
					continue
				}
				payload.MetaAccountID = account
				summary.AccountID = account
				key := spend.AdID + ":" + spend.Date
				if previous, ok := spendMap[key]; ok && previous != spend {
					diagnostic("conflicting_record", "Files contain conflicting amounts for the same ad and day.", summary.RowCount, "")
				} else {
					spendMap[key] = spend
				}
				sources[spend.AdID] = true
			}
			detailRows++
		}
		if detailRows == 0 {
			diagnostic("unsupported_export", "This export has no usable detail. Export records with source IDs and dates.", 0, "")
		}
		for id := range sources {
			summary.SourceIDs = append(summary.SourceIDs, id)
		}
		sort.Strings(summary.SourceIDs)
		preview.Files = append(preview.Files, summary)
	}
	for _, l := range leadMap {
		payload.Leads = append(payload.Leads, l)
	}
	sort.Slice(payload.Leads, func(i, j int) bool { return payload.Leads[i].ID < payload.Leads[j].ID })
	for _, d := range spendMap {
		payload.Spend = append(payload.Spend, d)
	}
	sort.Slice(payload.Spend, func(i, j int) bool {
		if payload.Spend[i].AdID == payload.Spend[j].AdID {
			return payload.Spend[i].Date < payload.Spend[j].Date
		}
		return payload.Spend[i].AdID < payload.Spend[j].AdID
	})
	preview.Ready = len(preview.RequiredFields) == 0
	for _, f := range preview.Files {
		if len(f.Errors) > 0 {
			preview.Ready = false
		}
	}
	return preview, payload, nil
}
func validUploadedPeriod(start, end string) bool {
	a, e := time.Parse(time.DateOnly, start)
	b, f := time.Parse(time.DateOnly, end)
	return e == nil && f == nil && a.Format(time.DateOnly) == start && b.Format(time.DateOnly) == end && !b.Before(a)
}
func normalizeExportID(value string, prefixes ...string) string {
	for _, prefix := range prefixes {
		if strings.HasPrefix(value, prefix) {
			value = strings.TrimPrefix(value, prefix)
			break
		}
	}
	if len(value) > 64 || !decimalReportID.MatchString(value) || strings.Trim(value, "0") == "" {
		return ""
	}
	return value
}
func parseExportAmount(raw string) (int64, error) {
	if !reportAmount.MatchString(raw) {
		return 0, ErrReportInput
	}
	parts := strings.SplitN(raw, ".", 2)
	fraction := "00"
	if len(parts) == 2 {
		fraction = (parts[1] + "0")[:2]
	}
	return strconv.ParseInt(parts[0]+fraction, 10, 64)
}
func decodeMetaExport(data []byte) (string, error) {
	if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		data = data[3:]
	}
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		little := data[0] == 0xff
		data = data[2:]
		if len(data)%2 != 0 {
			return "", ErrReportMedia
		}
		units := make([]uint16, len(data)/2)
		for i := range units {
			if little {
				units[i] = binary.LittleEndian.Uint16(data[i*2:])
			} else {
				units[i] = binary.BigEndian.Uint16(data[i*2:])
			}
		}
		for i := 0; i < len(units); i++ {
			if units[i] >= 0xd800 && units[i] <= 0xdbff {
				if i+1 >= len(units) || units[i+1] < 0xdc00 || units[i+1] > 0xdfff {
					return "", ErrReportMedia
				}
				i++
			} else if units[i] >= 0xdc00 && units[i] <= 0xdfff {
				return "", ErrReportMedia
			}
		}
		return string(utf16.Decode(units)), nil
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", ErrReportMedia
	}
	return string(data), nil
}

func parseExportLead(get func(string) string, period ReportFileMetadata, zone string) (importedLead, *store.ImportDiagnostic) {
	lead := importedLead{ID: normalizeExportID(get("id"), "l:", "I:"), FormID: normalizeExportID(get("form_id"), "f:"), AdID: normalizeExportID(get("ad_id"), "ag:"), Source: "unknown"}
	at, err := time.Parse(time.RFC3339Nano, get("created_time"))
	if err != nil {
		at, err = time.Parse("2006-01-02T15:04:05-0700", get("created_time"))
	}
	if err != nil {
		return lead, &store.ImportDiagnostic{Code: "invalid_date", Message: "A lead needs a timestamp with an explicit offset."}
	}
	if lead.ID == "" || lead.FormID == "" {
		return lead, &store.ImportDiagnostic{Code: "invalid_row", Message: "A lead needs a valid ID, form and timestamp with offset."}
	}
	if zone != "" && period.StartDate != "" {
		location, _ := time.LoadLocation(zone)
		date := at.In(location).Format(time.DateOnly)
		if date < period.StartDate || date > period.EndDate {
			return lead, &store.ImportDiagnostic{Code: "date_range_mismatch", Message: "A lead falls outside the confirmed export period."}
		}
	}
	switch strings.ToLower(get("is_organic")) {
	case "true":
		lead.Source = "organic"
	case "false":
		if lead.AdID != "" {
			lead.Source = "paid_form"
		}
	}
	lead.SubmittedAt = at.UTC().Truncate(time.Microsecond)
	lead.Contact = normalizeReportingContact(reportingContact{Email: get("email"), Phone: get("phone_number"), Name: get("full_name")}, "US")
	return lead, nil
}

func parseLeadsCenterLead(get func(string) string, period ReportFileMetadata, zone string) (importedLead, *store.ImportDiagnostic) {
	lead := importedLead{Source: "unknown"}
	if zone == "" {
		return lead, &store.ImportDiagnostic{Code: "invalid_date", Message: "Choose the ad account timezone to interpret Leads Center dates."}
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return lead, &store.ImportDiagnostic{Code: "invalid_date", Message: "Choose a valid ad account timezone."}
	}
	at, err := time.ParseInLocation("01/02/2006 3:04pm", strings.ToLower(get("Created")), location)
	if err != nil {
		return lead, &store.ImportDiagnostic{Code: "invalid_date", Message: "Use an original Leads Center export with dates such as 09/30/2026 3:01pm."}
	}
	date := at.Format(time.DateOnly)
	if period.StartDate != "" && (date < period.StartDate || date > period.EndDate) {
		return lead, &store.ImportDiagnostic{Code: "date_range_mismatch", Message: "A lead falls outside the confirmed export period."}
	}
	lead.SubmittedAt = at.UTC()
	lead.Contact = normalizeReportingContact(reportingContact{Email: get("Email"), Phone: get("Phone"), Name: get("Name")}, "US")
	switch strings.ToLower(get("Source")) {
	case "paid":
		lead.Source = "paid_form"
	case "organic":
		lead.Source = "organic"
	}
	// Leads Center omits Meta IDs. Keep repeat exports stable when pipeline fields change.
	identity, _ := json.Marshal([]string{lead.SubmittedAt.Format(time.RFC3339), get("Form"), lead.Contact.Email, lead.Contact.Phone, lead.Contact.Name})
	digest := sha256.Sum256(identity)
	lead.ID = "leads-center:" + hex.EncodeToString(digest[:])
	return lead, nil
}

func isExportSummary(get func(string) string) bool {
	// Meta's summary has no ad or reporting date. It never certifies coverage.
	return (get("Account ID") == "" || get("Account ID") == "0") && (get("Ad ID") == "" || get("Ad ID") == "0") && get("Reporting starts") == "" && get("Reporting ends") == ""
}
func parseExportSpend(get func(string) string, period ReportFileMetadata, savedAccount string) (store.ReportingSpend, string, *store.ImportDiagnostic) {
	account := normalizeExportID(get("Account ID"))
	ad := normalizeExportID(get("Ad ID"))
	first, last := get("Reporting starts"), get("Reporting ends")
	amount, err := parseExportAmount(get("Amount spent (USD)"))
	spend := store.ReportingSpend{AdID: ad, Date: first, Currency: "USD", AmountMinor: amount}
	if err != nil {
		return spend, account, &store.ImportDiagnostic{Code: "invalid_amount", Message: "Spend must be a nonnegative USD amount with at most two decimal places."}
	}
	if !validUploadedPeriod(first, last) {
		return spend, account, &store.ImportDiagnostic{Code: "invalid_date", Message: "Spend rows need valid reporting dates."}
	}
	if first != last {
		return spend, account, &store.ImportDiagnostic{Code: "unsupported_export", Message: "Export daily ad rows using the Day breakdown."}
	}
	if account == "" || ad == "" {
		return spend, account, &store.ImportDiagnostic{Code: "invalid_row", Message: "Export daily ad rows with account/ad IDs and nonnegative USD spend."}
	}
	if period.StartDate != "" && (first < period.StartDate || last > period.EndDate) {
		return spend, account, &store.ImportDiagnostic{Code: "date_range_mismatch", Message: "A daily row falls outside the confirmed export period."}
	}
	if savedAccount != "" && savedAccount != account {
		return spend, account, &store.ImportDiagnostic{Code: "account_mismatch", Message: "Use exports from the same ad account."}
	}
	return spend, account, nil
}
