package meta

import (
	"context"
	"encoding/json"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/currency"
)

const reportingRecordLimit = 100000

type PageGrant struct {
	PageID      string `json:"page_id"`
	AccessToken string `json:"access_token"`
}

func (PageGrant) String() string { return "[Meta Page grant]" }

func (c *Client) PageGrants(ctx context.Context, token, subject string) ([]PageGrant, error) {
	if !ValidDatasetID(subject) {
		return nil, ErrUnavailable
	}
	grants := []PageGrant{}
	seen := map[string]string{}
	err := c.pages(ctx, "/"+subject+"/accounts", "id,access_token", token, func(raw json.RawMessage) error {
		var row struct {
			ID    string `json:"id"`
			Token string `json:"access_token"`
		}
		if json.Unmarshal(raw, &row) != nil || !ValidDatasetID(row.ID) || strings.TrimSpace(row.Token) == "" {
			return ErrUnavailable
		}
		if previous, ok := seen[row.ID]; ok {
			if previous != row.Token {
				return ErrUnavailable
			}
			return nil
		}
		if len(grants) >= reportingRecordLimit {
			return ErrUnavailable
		}
		seen[row.ID] = row.Token
		grants = append(grants, PageGrant{PageID: row.ID, AccessToken: row.Token})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return grants, nil
}

// SystemPageGrants always derives Page access from the current system user.
// Legacy Page grants from a person's login are never a worker fallback.
func (c *Client) SystemPageGrants(ctx context.Context, token string) ([]PageGrant, error) {
	inspection, err := c.InspectToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if !inspection.CanReadLeads() {
		return nil, ErrPermission
	}
	return c.PageGrants(ctx, token, inspection.Subject)
}

type ReportingAd struct {
	ID                   string
	CreatedAt, UpdatedAt time.Time
	CreativeID, PageID   string
	FormIDs              []string
	Classification       string
}

// ListAdsAndCreatives returns current associations, not historical proof.
func (c *Client) ListAdsAndCreatives(ctx context.Context, token, account string) ([]ReportingAd, error) {
	if !ValidAccountID(account) {
		return nil, ErrUnavailable
	}
	ads := []ReportingAd{}
	seen := map[string]ReportingAd{}
	err := c.pages(ctx, "/"+account+"/ads", "id,account_id,created_time,updated_time,creative{id,object_story_spec}", token, func(raw json.RawMessage) error {
		var row struct {
			ID        string `json:"id"`
			AccountID string `json:"account_id"`
			Created   string `json:"created_time"`
			Updated   string `json:"updated_time"`
			Creative  struct {
				ID    string `json:"id"`
				Story struct {
					PageID string        `json:"page_id"`
					Link   *creativeLink `json:"link_data"`
					Video  *creativeLink `json:"video_data"`
				} `json:"object_story_spec"`
			} `json:"creative"`
		}
		if json.Unmarshal(raw, &row) != nil || !ValidDatasetID(row.ID) || row.AccountID != strings.TrimPrefix(account, "act_") {
			return ErrUnavailable
		}
		created, e1 := graphTime(row.Created)
		updated, e2 := graphTime(row.Updated)
		if e1 != nil || e2 != nil || updated.Before(created) {
			return ErrUnavailable
		}
		ad := ReportingAd{Classification: "unknown", ID: row.ID, CreatedAt: created, UpdatedAt: updated, CreativeID: row.Creative.ID, PageID: row.Creative.Story.PageID}
		forms := map[string]bool{}
		for _, link := range []*creativeLink{row.Creative.Story.Link, row.Creative.Story.Video} {
			if link == nil {
				continue
			}
			if (strings.HasPrefix(link.Link, "https://") || strings.HasPrefix(link.Link, "http://")) && ValidDatasetID(ad.CreativeID) && ValidDatasetID(ad.PageID) {
				ad.Classification = "non_form"
			}
			if link.CallToAction.Value.FormID != "" {
				forms[link.CallToAction.Value.FormID] = true
			}
			for _, child := range link.Children {
				if child.CallToAction.Value.FormID != "" {
					forms[child.CallToAction.Value.FormID] = true
				}
			}
		}
		for id := range forms {
			if !ValidDatasetID(id) {
				return ErrUnavailable
			}
			ad.FormIDs = append(ad.FormIDs, id)
		}
		sort.Strings(ad.FormIDs)
		if len(ad.FormIDs) > 0 {
			ad.Classification = "form"
		}
		if len(ad.FormIDs) > 0 && (!ValidDatasetID(ad.PageID) || !ValidDatasetID(ad.CreativeID)) {
			return ErrUnavailable
		}
		if previous, ok := seen[ad.ID]; ok {
			if !reflect.DeepEqual(previous, ad) {
				return ErrUnavailable
			}
			return nil
		}
		if len(ads) >= reportingRecordLimit {
			return ErrUnavailable
		}
		seen[ad.ID] = ad
		ads = append(ads, ad)
		return nil
	}, url.Values{"effective_status": {`["ACTIVE","PAUSED","ARCHIVED","DELETED","CAMPAIGN_PAUSED","ADSET_PAUSED","DISAPPROVED","PENDING_REVIEW","PREAPPROVED","PENDING_BILLING_INFO","IN_PROCESS","WITH_ISSUES"]`}})
	if err != nil {
		return nil, err
	}
	return ads, nil
}

type creativeLink struct {
	Link         string `json:"link"`
	CallToAction struct {
		Value struct {
			FormID string `json:"lead_gen_form_id"`
		} `json:"value"`
	} `json:"call_to_action"`
	Children []creativeLink `json:"child_attachments"`
}

type LeadContact struct{ Email, Phone, Name string }

func (LeadContact) String() string { return "[Meta lead contact]" }

type AdLead struct {
	ID, AdID, FormID string
	CreatedAt        time.Time
	Organic          *bool
	Contact          LeadContact
}

func (AdLead) String() string { return "[Meta lead]" }

func (c *Client) ListAdLeads(ctx context.Context, token, adID string, start, end time.Time) ([]AdLead, error) {
	if !ValidDatasetID(adID) || start.IsZero() || !end.After(start) {
		return nil, ErrUnavailable
	}
	filter, _ := json.Marshal([]map[string]any{{"field": "time_created", "operator": "GREATER_THAN_OR_EQUAL", "value": start.Unix()}, {"field": "time_created", "operator": "LESS_THAN", "value": end.Unix()}})
	result := []AdLead{}
	seen := map[string]AdLead{}
	err := c.pages(ctx, "/"+adID+"/leads", "id,ad_id,form_id,created_time,is_organic,field_data", token, func(raw json.RawMessage) error {
		lead, err := decodeReportingLead(raw)
		if err != nil || lead.CreatedAt.Before(start) || !lead.CreatedAt.Before(end) || (lead.AdID != "" && lead.AdID != adID) {
			return ErrUnavailable
		}
		if old, ok := seen[lead.ID]; ok {
			if !reflect.DeepEqual(old, lead) {
				return ErrUnavailable
			}
			return nil
		}
		if len(result) >= reportingRecordLimit {
			return ErrUnavailable
		}
		seen[lead.ID] = lead
		result = append(result, lead)
		return nil
	}, url.Values{"filtering": {string(filter)}})
	if err != nil {
		return nil, err
	}
	return result, nil
}

type DailyAdSpend struct {
	AdID, Date, Currency string
	AmountMinor          int64
}

func (c *Client) ListDailyAdSpend(ctx context.Context, token, account, start, end string) ([]DailyAdSpend, error) {
	first, e1 := time.Parse(time.DateOnly, start)
	last, e2 := time.Parse(time.DateOnly, end)
	if !ValidAccountID(account) || e1 != nil || e2 != nil || last.Before(first) {
		return nil, ErrUnavailable
	}
	bounds, _ := json.Marshal(map[string]string{"since": start, "until": end})
	result := []DailyAdSpend{}
	seen := map[string]DailyAdSpend{}
	err := c.pages(ctx, "/"+account+"/insights", "ad_id,date_start,date_stop,spend,account_currency", token, func(raw json.RawMessage) error {
		var row struct {
			AdID     string  `json:"ad_id"`
			Start    string  `json:"date_start"`
			Stop     string  `json:"date_stop"`
			Spend    *string `json:"spend"`
			Currency string  `json:"account_currency"`
		}
		if json.Unmarshal(raw, &row) != nil || !ValidDatasetID(row.AdID) || row.Spend == nil || row.Start != row.Stop {
			return ErrUnavailable
		}
		day, err := time.Parse(time.DateOnly, row.Start)
		if err != nil || day.Before(first) || day.After(last) {
			return ErrUnavailable
		}
		amount, err := minorAmount(*row.Spend, row.Currency)
		if err != nil {
			return ErrUnavailable
		}
		spend := DailyAdSpend{AdID: row.AdID, Date: row.Start, Currency: row.Currency, AmountMinor: amount}
		key := row.AdID + ":" + row.Start
		if old, ok := seen[key]; ok {
			if old != spend {
				return ErrUnavailable
			}
			return nil
		}
		if len(result) >= reportingRecordLimit {
			return ErrUnavailable
		}
		seen[key] = spend
		result = append(result, spend)
		return nil
	}, url.Values{"level": {"ad"}, "time_increment": {"1"}, "time_range": {string(bounds)}})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func minorAmount(value, code string) (int64, error) {
	unit, err := currency.ParseISO(code)
	if err != nil || unit == currency.XXX || code != unit.String() {
		return 0, ErrUnavailable
	}
	scale, _ := currency.Standard.Rounding(unit)
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, ErrUnavailable
	}
	for _, part := range parts {
		if part == "" {
			return 0, ErrUnavailable
		}
		for _, ch := range part {
			if ch < '0' || ch > '9' {
				return 0, ErrUnavailable
			}
		}
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	if len(fraction) > scale {
		if strings.Trim(fraction[scale:], "0") != "" {
			return 0, ErrUnavailable
		}
		fraction = fraction[:scale]
	}
	fraction += strings.Repeat("0", scale-len(fraction))
	amount, err := strconv.ParseInt(parts[0]+fraction, 10, 64)
	if err != nil {
		return 0, ErrUnavailable
	}
	return amount, nil
}

func graphTime(value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05-0700"} {
		if parsed, err := time.Parse(layout, value); err == nil && !parsed.IsZero() {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, ErrUnavailable
}

func decodeReportingLead(raw json.RawMessage) (AdLead, error) {
	var row struct {
		ID      string `json:"id"`
		AdID    string `json:"ad_id"`
		FormID  string `json:"form_id"`
		Created string `json:"created_time"`
		Organic *bool  `json:"is_organic"`
		Fields  []struct {
			Name   string   `json:"name"`
			Values []string `json:"values"`
		} `json:"field_data"`
	}
	if json.Unmarshal(raw, &row) != nil || !ValidDatasetID(row.ID) {
		return AdLead{}, ErrUnavailable
	}
	created, err := graphTime(row.Created)
	if err != nil || (row.AdID != "" && !ValidDatasetID(row.AdID)) || (row.FormID != "" && !ValidDatasetID(row.FormID)) {
		return AdLead{}, ErrUnavailable
	}
	lead := AdLead{ID: row.ID, AdID: row.AdID, FormID: row.FormID, CreatedAt: created, Organic: row.Organic}
	fields := map[string]string{}
	for _, f := range row.Fields {
		switch f.Name {
		case "email", "phone_number", "full_name", "first_name", "last_name":
		default:
			continue
		}
		if len(f.Values) != 1 {
			return AdLead{}, ErrUnavailable
		}
		if old, ok := fields[f.Name]; ok && old != f.Values[0] {
			return AdLead{}, ErrUnavailable
		}
		fields[f.Name] = f.Values[0]
	}
	name := fields["full_name"]
	if name == "" {
		name = strings.TrimSpace(fields["first_name"] + " " + fields["last_name"])
	}
	lead.Contact = LeadContact{Email: fields["email"], Phone: fields["phone_number"], Name: name}
	return lead, nil
}
