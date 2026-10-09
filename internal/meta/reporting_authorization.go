package meta

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strings"
)

// ProvisionReportingPages assigns only Pages authorized by the person AND
// owned by or shared with the selected business. No partial scope is returned.
func (c *Client) ProvisionReportingPages(ctx context.Context, userToken, businessID, systemToken string, inspection Inspection, authorized []PageGrant) ([]string, error) {
	if !inspection.CanReadLeads() || len(authorized) == 0 {
		return nil, ErrPermission
	}
	if !ValidDatasetID(businessID) || !ValidDatasetID(inspection.Subject) {
		return nil, ErrUnavailable
	}
	businessPages := map[string]bool{}
	for _, edge := range []string{"owned_pages", "client_pages"} {
		err := c.pages(ctx, "/"+businessID+"/"+edge, "id", userToken, func(raw json.RawMessage) error {
			var page struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(raw, &page) != nil || !ValidDatasetID(page.ID) {
				return ErrUnavailable
			}
			if len(businessPages) >= reportingRecordLimit {
				return ErrUnavailable
			}
			businessPages[page.ID] = true
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	assignedTasks := map[string][]string{}
	if err := c.pages(ctx, "/"+inspection.Subject+"/assigned_pages", "id,tasks", systemToken, func(raw json.RawMessage) error {
		var page struct {
			ID    string   `json:"id"`
			Tasks []string `json:"tasks"`
		}
		if json.Unmarshal(raw, &page) != nil || !ValidDatasetID(page.ID) || page.Tasks == nil {
			return ErrUnavailable
		}
		if len(assignedTasks) >= reportingRecordLimit {
			return ErrUnavailable
		}
		assignedTasks[page.ID] = page.Tasks
		return nil
	}); err != nil {
		return nil, err
	}
	pages := []string{}
	for _, page := range authorized {
		if !businessPages[page.PageID] {
			continue
		}
		if err := c.assignReportingPage(ctx, userToken, page.PageID, inspection.Subject, assignedTasks[page.PageID]); err != nil {
			return nil, err
		}
		pages = append(pages, page.PageID)
	}
	if len(pages) == 0 {
		return nil, ErrPermission
	}
	grants, err := c.ReportingPageGrants(ctx, systemToken, pages)
	if err != nil {
		return nil, err
	}
	for _, grant := range grants {
		if err := c.verifyReportingLeadAccess(ctx, grant); err != nil {
			return nil, err
		}
	}
	sort.Strings(pages)
	return pages, nil
}

func (c *Client) verifyReportingLeadAccess(ctx context.Context, grant PageGrant) error {
	forms, err := c.ListLeadForms(ctx, grant.AccessToken, grant.PageID)
	if err != nil {
		return err
	}
	for _, formID := range forms {
		// Page access alone does not prove lead access when the business
		// customizes Leads Access Manager. Probe without reading contacts.
		var result struct {
			Data *[]json.RawMessage `json:"data"`
		}
		if err := c.get(ctx, "/"+formID+"/leads", url.Values{"fields": {"id"}, "limit": {"1"}}, grant.AccessToken, false, &result); err != nil {
			return err
		}
		if result.Data == nil {
			return ErrUnavailable
		}
	}
	return nil
}

// Inspect the system user's own assignments, not Page /assigned_users reads,
// which require pages_manage_metadata. The user grant is used only for setup.
func (c *Client) assignReportingPage(ctx context.Context, userToken, pageID, systemUserID string, existingTasks []string) error {
	tasks := map[string]bool{}
	for _, task := range existingTasks {
		tasks[task] = true
	}
	profilePlus := false
	for task := range tasks {
		profilePlus = profilePlus || strings.HasPrefix(task, "PROFILE_PLUS_")
	}
	missing := false
	for _, task := range []string{"ADVERTISE", "ANALYZE", "MANAGE_LEADS"} {
		if profilePlus {
			task = "PROFILE_PLUS_" + task
		}
		if !tasks[task] {
			tasks[task] = true
			missing = true
		}
	}
	if !missing {
		return nil
	}
	merged := make([]string, 0, len(tasks))
	for task := range tasks {
		merged = append(merged, task)
	}
	sort.Strings(merged)
	encoded, _ := json.Marshal(merged)
	var result struct {
		Success *bool `json:"success"`
	}
	if err := c.post(ctx, "/"+pageID+"/assigned_users", url.Values{"user": {systemUserID}, "tasks": {string(encoded)}}, userToken, &result); err != nil {
		return err
	}
	if result.Success == nil || !*result.Success {
		return ErrUnavailable
	}
	return nil
}

// ReportingPageGrants refreshes only the successfully provisioned scope. An
// inaccessible Page fails the attempt rather than silently reducing coverage.
func (c *Client) ReportingPageGrants(ctx context.Context, token string, pageIDs []string) ([]PageGrant, error) {
	if len(pageIDs) == 0 {
		return nil, ErrPermission
	}
	grants, err := c.SystemPageGrants(ctx, token)
	if err != nil {
		return nil, err
	}
	byID := map[string]PageGrant{}
	for _, grant := range grants {
		byID[grant.PageID] = grant
	}
	result := make([]PageGrant, 0, len(pageIDs))
	for _, id := range pageIDs {
		grant, ok := byID[id]
		if !ok {
			return nil, ErrPermission
		}
		result = append(result, grant)
	}
	return result, nil
}
