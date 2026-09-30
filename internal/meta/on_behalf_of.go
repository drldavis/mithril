package meta

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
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
	accessToken, err := c.clientSystemToken(ctx, businessID)
	if errors.Is(err, ErrPermission) {
		var relationship struct {
			ID string `json:"id"`
		}
		relationshipErr := c.post(ctx, "/"+c.config.PartnerBusinessID+"/managed_businesses", url.Values{
			"existing_client_business_id": {businessID},
		}, userToken, &relationship)
		accessToken, err = c.clientSystemToken(ctx, businessID)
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
	if err = c.assignClientAsset(ctx, userToken, businessID, accountID, inspection.Subject, "ANALYZE"); err != nil {
		return Token{}, Inspection{}, err
	}
	if _, err = c.Dataset(ctx, accessToken, datasetID); err != nil {
		return Token{}, Inspection{}, err
	}
	return Token{AccessToken: accessToken}, inspection, nil
}

func (c *Client) clientSystemToken(ctx context.Context, businessID string) (string, error) {
	var result struct {
		AccessToken string `json:"access_token"`
	}
	err := c.post(ctx, "/"+businessID+"/access_token", url.Values{
		"scope": {onBehalfOfScopes}, "app_id": {c.config.AppID},
	}, c.config.PartnerSystemUserToken, &result)
	if err != nil {
		return "", err
	}
	if result.AccessToken == "" {
		return "", ErrUnavailable
	}
	return result.AccessToken, nil
}

func (c *Client) assignClientAsset(ctx context.Context, userToken, businessID, assetID, systemUserID, task string) error {
	assigned := false
	err := c.pages(ctx, "/"+assetID+"/assigned_users", "id,tasks", userToken, func(raw json.RawMessage) error {
		var user struct {
			ID    string   `json:"id"`
			Tasks []string `json:"tasks"`
		}
		if json.Unmarshal(raw, &user) != nil || !ValidDatasetID(user.ID) {
			return ErrUnavailable
		}
		if user.ID == systemUserID {
			for _, assignedTask := range user.Tasks {
				if assignedTask == task {
					assigned = true
				}
			}
		}
		return nil
	}, url.Values{"business": {businessID}})
	if err != nil || assigned {
		return err
	}
	var result struct {
		Success *bool `json:"success"`
	}
	err = c.post(ctx, "/"+assetID+"/assigned_users", url.Values{
		"user": {systemUserID}, "tasks": {task},
	}, userToken, &result)
	if err != nil {
		return err
	}
	if result.Success == nil || !*result.Success {
		return ErrUnavailable
	}
	return nil
}
