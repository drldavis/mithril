package meta

import (
	"context"
	"encoding/json"
	"net/url"
	"reflect"
	"time"
)

// ListTestLeads reads only Meta's explicit test-lead edge, never general organic
// submissions. The selected Page must own the form before its leads are read.
func (c *Client) ListTestLeads(ctx context.Context, token, pageID, formID string, asOf time.Time) ([]AdLead, error) {
	if !ValidDatasetID(pageID) || !ValidDatasetID(formID) || token == "" || asOf.IsZero() {
		return nil, ErrUnavailable
	}
	var form struct {
		ID   string `json:"id"`
		Page struct {
			ID string `json:"id"`
		} `json:"page"`
	}
	if err := c.get(ctx, "/"+formID, url.Values{"fields": {"id,page"}}, token, false, &form); err != nil {
		return nil, err
	}
	if form.ID != formID || form.Page.ID != pageID {
		return nil, ErrPermission
	}
	result := []AdLead{}
	seen := map[string]AdLead{}
	err := c.pages(ctx, "/"+formID+"/test_leads", "id,form_id,created_time,field_data", token, func(raw json.RawMessage) error {
		lead, err := decodeReportingLead(raw)
		if err != nil || lead.FormID != formID || lead.CreatedAt.After(asOf) {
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
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ListLeadForms discovers the forms on an explicitly authorized Page.
func (c *Client) ListLeadForms(ctx context.Context, token, pageID string) ([]string, error) {
	if !ValidDatasetID(pageID) || token == "" {
		return nil, ErrUnavailable
	}
	forms := []string{}
	seen := map[string]bool{}
	err := c.pages(ctx, "/"+pageID+"/leadgen_forms", "id", token, func(raw json.RawMessage) error {
		var row struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &row) != nil || !ValidDatasetID(row.ID) {
			return ErrUnavailable
		}
		if seen[row.ID] {
			return nil
		}
		if len(forms) >= reportingRecordLimit {
			return ErrUnavailable
		}
		seen[row.ID] = true
		forms = append(forms, row.ID)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return forms, nil
}
