package meta

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strings"

	"github.com/drldavis/mithril/internal/pagination"
)

type AdAccount struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Currency   string `json:"currency"`
	Timezone   string `json:"timezone"`
	BusinessID string `json:"-"`
}

type Dataset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const FlywheelDatasetName = "Flywheel Purchases"

type Assets struct {
	AdAccounts []AdAccount `json:"ad_accounts"`
}

func (c *Client) Assets(ctx context.Context, token, business string) (Assets, error) {
	result := Assets{AdAccounts: []AdAccount{}}
	accounts := map[string]AdAccount{}
	for _, edge := range []string{"owned_ad_accounts", "client_ad_accounts"} {
		err := c.pages(ctx, "/"+business+"/"+edge, "id,name,currency,timezone_name", token, func(raw json.RawMessage) error {
			var wire struct {
				ID       string `json:"id"`
				Name     string `json:"name"`
				Currency string `json:"currency"`
				Timezone string `json:"timezone_name"`
			}
			if json.Unmarshal(raw, &wire) != nil || !ValidAccountID(wire.ID) ||
				strings.TrimSpace(wire.Name) == "" || wire.Currency == "" || wire.Timezone == "" {
				return ErrUnavailable
			}
			accounts[wire.ID] = AdAccount{ID: wire.ID, Name: wire.Name, Currency: wire.Currency, Timezone: wire.Timezone}
			return nil
		})
		if err != nil {
			return Assets{}, err
		}
	}
	for _, row := range accounts {
		result.AdAccounts = append(result.AdAccounts, row)
	}
	sort.Slice(result.AdAccounts, func(i, j int) bool { return result.AdAccounts[i].ID < result.AdAccounts[j].ID })
	return result, nil
}

func (c *Client) UserAssets(ctx context.Context, token string) (Assets, error) {
	result := Assets{AdAccounts: []AdAccount{}}
	businesses := []string{}
	err := c.pages(ctx, "/me/businesses", "id", token, func(raw json.RawMessage) error {
		var business struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &business) != nil || !ValidDatasetID(business.ID) {
			return ErrUnavailable
		}
		businesses = append(businesses, business.ID)
		return nil
	})
	if err != nil {
		return Assets{}, err
	}
	accounts := map[string]AdAccount{}
	for _, businessID := range businesses {
		err = c.pages(ctx, "/"+businessID+"/owned_ad_accounts", "id,name,currency,timezone_name", token, func(raw json.RawMessage) error {
			var wire struct {
				ID       string `json:"id"`
				Name     string `json:"name"`
				Currency string `json:"currency"`
				Timezone string `json:"timezone_name"`
			}
			if json.Unmarshal(raw, &wire) != nil || !ValidAccountID(wire.ID) ||
				strings.TrimSpace(wire.Name) == "" || wire.Currency == "" || wire.Timezone == "" {
				return ErrUnavailable
			}
			if previous, exists := accounts[wire.ID]; exists && previous.BusinessID != businessID {
				return ErrUnavailable
			}
			accounts[wire.ID] = AdAccount{ID: wire.ID, Name: wire.Name, Currency: wire.Currency,
				Timezone: wire.Timezone, BusinessID: businessID}
			return nil
		})
		if err != nil {
			return Assets{}, err
		}
	}
	for _, account := range accounts {
		result.AdAccounts = append(result.AdAccounts, account)
	}
	sort.Slice(result.AdAccounts, func(i, j int) bool { return result.AdAccounts[i].ID < result.AdAccounts[j].ID })
	return result, nil
}

func (c *Client) BusinessDatasets(ctx context.Context, token, business string) ([]Dataset, error) {
	return c.datasets(ctx, "/"+business+"/ads_dataset", token)
}

func (c *Client) Dataset(ctx context.Context, token, datasetID string) (Dataset, error) {
	var result Dataset
	if err := c.get(ctx, "/"+datasetID, url.Values{"fields": {"id,name"}}, token, false, &result); err != nil {
		return Dataset{}, err
	}
	if result.ID != datasetID || result.Name != FlywheelDatasetName {
		return Dataset{}, ErrUnavailable
	}
	return result, nil
}

func (c *Client) CreateDataset(ctx context.Context, token, business string) (Dataset, error) {
	var result struct {
		ID string `json:"id"`
	}
	if err := c.post(ctx, "/"+business+"/ads_dataset", url.Values{"name": {FlywheelDatasetName}}, token, &result); err != nil {
		return Dataset{}, err
	}
	if !ValidDatasetID(result.ID) {
		return Dataset{}, ErrUnavailable
	}
	return Dataset{ID: result.ID, Name: FlywheelDatasetName}, nil
}

func (c *Client) AssociateDataset(ctx context.Context, token, business, dataset, account string) error {
	var result struct {
		Success *bool  `json:"success"`
		ID      string `json:"id"`
	}
	return c.post(ctx, "/"+dataset+"/shared_accounts", url.Values{
		"account_id": {strings.TrimPrefix(account, "act_")}, "business": {business},
	}, token, &result)
}

func (c *Client) DatasetLinked(ctx context.Context, token, account, dataset string) (bool, error) {
	rows, err := c.datasets(ctx, "/"+account+"/adspixels", token)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.ID == dataset {
			return true, nil
		}
	}
	return false, nil
}

func (c *Client) datasets(ctx context.Context, path, token string) ([]Dataset, error) {
	result := []Dataset{}
	err := c.pages(ctx, path, "id,name,is_unavailable", token, func(raw json.RawMessage) error {
		var wire struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Unavailable bool   `json:"is_unavailable"`
		}
		if json.Unmarshal(raw, &wire) != nil {
			return ErrUnavailable
		}
		if wire.Unavailable {
			return nil
		}
		if !ValidDatasetID(wire.ID) || strings.TrimSpace(wire.Name) == "" {
			return ErrUnavailable
		}
		result = append(result, Dataset{ID: wire.ID, Name: wire.Name})
		return nil
	})
	return result, err
}

func (c *Client) pages(ctx context.Context, path, fields, token string, visit func(json.RawMessage) error, extra ...url.Values) error {
	query := url.Values{"fields": {fields}}
	for _, values := range extra {
		for key, value := range values {
			query[key] = value
		}
	}
	expected, err := url.Parse(c.graphURL + path)
	if err != nil {
		return ErrUnavailable
	}
	seen := map[string]bool{}
	for pageNumber := 0; ; pageNumber++ {
		if err := pagination.Take(ctx); err != nil {
			return err
		}
		if pageNumber >= 10000 {
			return ErrUnavailable
		}
		var page struct {
			Data   []json.RawMessage `json:"data"`
			Paging json.RawMessage   `json:"paging"`
		}
		if err := c.get(ctx, path, query, token, false, &page); err != nil {
			return err
		}
		if page.Data == nil {
			return ErrUnavailable
		}
		for _, raw := range page.Data {
			if err := visit(raw); err != nil {
				return err
			}
		}
		if len(page.Paging) == 0 {
			return nil
		}
		var paging struct {
			Next json.RawMessage `json:"next"`
		}
		rawPaging := bytes.TrimSpace(page.Paging)
		if len(rawPaging) == 0 || rawPaging[0] != '{' || json.Unmarshal(rawPaging, &paging) != nil {
			return ErrUnavailable
		}
		if len(paging.Next) == 0 {
			return nil
		}
		var nextURL string
		if json.Unmarshal(paging.Next, &nextURL) != nil || nextURL == "" {
			return ErrUnavailable
		}
		next, err := url.Parse(nextURL)
		if err != nil || next.Scheme != expected.Scheme || next.Host != expected.Host ||
			next.Path != expected.Path || next.RawPath != "" || next.User != nil || next.Fragment != "" {
			return ErrUnavailable
		}
		nextQuery, err := url.ParseQuery(next.RawQuery)
		cursors := nextQuery["after"]
		if err != nil || len(cursors) != 1 || cursors[0] == "" || seen[cursors[0]] {
			return ErrUnavailable
		}
		seen[cursors[0]] = true
		query.Set("after", cursors[0])
	}
}
