package meta

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"sort"
)

const onBehalfOfScopes = "business_management,ads_management,ads_read"

func (c *Client) UsesOnBehalfOf() bool {
	return c.config.PartnerBusinessID != "" && c.config.PartnerSystemUserToken != ""
}

// ProvisionSystemUser creates or recovers the client's system user and grants it
// access to the selected ad account.
func (c *Client) ProvisionSystemUser(ctx context.Context, userToken, businessID, accountID, datasetID string) (Token, Inspection, error) {
	if !c.UsesOnBehalfOf() || !ValidDatasetID(businessID) || !ValidAccountID(accountID) || !ValidDatasetID(datasetID) {
		return Token{}, Inspection{}, ErrUnavailable
	}
	partnerToken := c.config.PartnerSystemUserToken
	partner, err := c.InspectToken(ctx, partnerToken)
	if err != nil || partner.Type != "SYSTEM_USER" {
		return Token{}, Inspection{}, ErrAuthorization
	}
	scopes := onBehalfOfScopes
	if partner.CanReadLeads() {
		scopes += ",leads_retrieval,pages_show_list,pages_read_engagement,pages_manage_ads"
	} else {
		slog.WarnContext(ctx, "Meta reporting provisioning unavailable", "reason", "partner_lead_permissions_required")
	}
	accessToken, err := c.clientSystemToken(ctx, businessID, scopes)
	if errors.Is(err, ErrPermission) {
		var relationship struct {
			ID string `json:"id"`
		}
		relationshipErr := c.post(ctx, "/"+c.config.PartnerBusinessID+"/managed_businesses", url.Values{
			"existing_client_business_id": {businessID},
		}, userToken, &relationship)
		accessToken, err = c.clientSystemToken(ctx, businessID, scopes)
		if err != nil {
			if relationshipErr != nil {
				return Token{}, Inspection{}, relationshipErr
			}
			return Token{}, Inspection{}, err
		}
	} else if err != nil {
		return Token{}, Inspection{}, err
	}
	inspection, err := c.InspectToken(ctx, accessToken)
	if err != nil || inspection.Type != "SYSTEM_USER" {
		return Token{}, Inspection{}, ErrAuthorization
	}
	var subject struct {
		ID string `json:"id"`
	}
	if err = c.get(ctx, "/me", url.Values{"fields": {"id"}}, accessToken, false, &subject); err != nil || subject.ID != inspection.Subject {
		return Token{}, Inspection{}, ErrAuthorization
	}
	if err = c.assignClientAsset(ctx, userToken, businessID, accountID, inspection.Subject, []string{"ADVERTISE", "ANALYZE"}); err != nil {
		return Token{}, Inspection{}, err
	}
	if _, err = c.Dataset(ctx, accessToken, datasetID); err != nil {
		return Token{}, Inspection{}, err
	}
	return Token{AccessToken: accessToken}, inspection, nil
}

func (c *Client) clientSystemToken(ctx context.Context, businessID, scopes string) (string, error) {
	var result struct {
		AccessToken string `json:"access_token"`
	}
	err := c.post(ctx, "/"+businessID+"/access_token", url.Values{
		"scope": {scopes}, "app_id": {c.config.AppID},
	}, c.config.PartnerSystemUserToken, &result)
	if errors.Is(err, ErrPermission) && scopes != onBehalfOfScopes {
		// Reporting permissions must not disable the existing ad/dataset connection.
		slog.WarnContext(ctx, "Meta reporting provisioning unavailable", "reason", "system_lead_permissions_denied")
		return c.clientSystemToken(ctx, businessID, onBehalfOfScopes)
	}
	if err != nil {
		return "", err
	}
	if result.AccessToken == "" {
		return "", ErrUnavailable
	}
	return result.AccessToken, nil
}

func (c *Client) assignClientAsset(ctx context.Context, userToken, businessID, assetID, systemUserID string, requiredTasks []string) error {
	tasks := map[string]bool{}
	err := c.pages(ctx, "/"+assetID+"/assigned_users", "id,tasks", userToken, func(raw json.RawMessage) error {
		var user struct {
			ID    string   `json:"id"`
			Tasks []string `json:"tasks"`
		}
		if json.Unmarshal(raw, &user) != nil || !ValidDatasetID(user.ID) {
			return ErrUnavailable
		}
		if user.ID == systemUserID {
			for _, task := range user.Tasks {
				tasks[task] = true
			}
		}
		return nil
	}, url.Values{"business": {businessID}})
	if err != nil {
		return err
	}
	missing := false
	for _, task := range requiredTasks {
		if !tasks[task] {
			missing = true
			tasks[task] = true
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
	err = c.post(ctx, "/"+assetID+"/assigned_users", url.Values{
		"user": {systemUserID}, "tasks": {string(encoded)},
	}, userToken, &result)
	if err != nil {
		return err
	}
	if result.Success == nil || !*result.Success {
		return ErrUnavailable
	}
	return nil
}
