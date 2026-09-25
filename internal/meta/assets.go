package meta

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strings"
)

type AdAccount struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Timezone string `json:"timezone"`
}

type Dataset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Assets struct {
	AdAccounts []AdAccount `json:"ad_accounts"`
	Datasets   []Dataset   `json:"datasets"`
}

func (c *Client) Assets(ctx context.Context, token, business string) (Assets, error) {
	result := Assets{AdAccounts: []AdAccount{}, Datasets: []Dataset{}}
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
	datasets := map[string]Dataset{}
	for _, edge := range []string{"owned_pixels", "client_pixels"} {
		rows, err := c.datasets(ctx, "/"+business+"/"+edge, token)
		if err != nil {
			return Assets{}, err
		}
		for _, row := range rows {
			datasets[row.ID] = row
		}
	}
	for _, row := range accounts {
		result.AdAccounts = append(result.AdAccounts, row)
	}
	for _, row := range datasets {
		result.Datasets = append(result.Datasets, row)
	}
	sort.Slice(result.AdAccounts, func(i, j int) bool { return result.AdAccounts[i].ID < result.AdAccounts[j].ID })
	sort.Slice(result.Datasets, func(i, j int) bool { return result.Datasets[i].ID < result.Datasets[j].ID })
	return result, nil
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

func (c *Client) pages(ctx context.Context, path, fields, token string, visit func(json.RawMessage) error) error {
	query := url.Values{"fields": {fields}}
	expected, err := url.Parse(c.graphURL + path)
	if err != nil {
		return ErrUnavailable
	}
	seen := map[string]bool{}
	for {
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
