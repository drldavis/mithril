package square

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ReportingPayments reads history when updatedSince is nil; otherwise it reads
// changes to payments of any age. The caller owns pagination and its checkpoint.
func (c *Client) ReportingPayments(ctx context.Context, token, location string, updatedSince *time.Time, upper time.Time, cursor string) (PaymentPage, error) {
	if location == "" || upper.IsZero() || (updatedSince != nil && updatedSince.After(upper)) {
		return PaymentPage{}, ErrInvalidResponse
	}
	q := url.Values{"location_id": {location}, "limit": {"100"}, "sort_order": {"ASC"}, "sort_field": {"CREATED_AT"}, "begin_time": {"1970-01-01T00:00:00Z"}, "end_time": {upper.UTC().Format(time.RFC3339Nano)}}
	if updatedSince != nil {
		q.Set("sort_field", "UPDATED_AT")
		q.Set("updated_at_begin_time", updatedSince.UTC().Format(time.RFC3339Nano))
		q.Set("updated_at_end_time", upper.UTC().Format(time.RFC3339Nano))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	var wire *struct {
		Payments []Payment `json:"payments"`
		Cursor   string    `json:"cursor"`
	}
	if err := c.request(ctx, http.MethodGet, "/v2/payments?"+q.Encode(), token, nil, &wire, true); err != nil {
		return PaymentPage{}, err
	}
	if wire == nil {
		return PaymentPage{}, ErrInvalidResponse
	}
	for _, p := range wire.Payments {
		if p.Validate() != nil || p.CreatedAt.IsZero() || p.CreatedAt.After(upper) || p.UpdatedAt.After(upper) || p.UpdatedAt.Before(p.CreatedAt) || p.LocationID != location {
			return PaymentPage{}, ErrInvalidResponse
		}
		if updatedSince != nil && (p.UpdatedAt.Before(*updatedSince) || p.UpdatedAt.After(upper)) {
			return PaymentPage{}, ErrInvalidResponse
		}
		if p.Status == "COMPLETED" {
			if p.TotalMoney == nil || p.TotalMoney.Amount == nil || *p.TotalMoney.Amount < 0 || !currencyPattern.MatchString(p.TotalMoney.Currency) || p.TotalMoney.Currency != p.AmountMoney.Currency {
				return PaymentPage{}, ErrInvalidResponse
			}
			if p.CardDetails != nil && p.CardDetails.Timeline != nil && p.CardDetails.Timeline.CapturedAt != nil {
				captured := *p.CardDetails.Timeline.CapturedAt
				if captured.After(p.UpdatedAt) || captured.After(upper) {
					return PaymentPage{}, ErrInvalidResponse
				}
			}
		}
	}
	return PaymentPage{Payments: wire.Payments, Cursor: wire.Cursor}, nil
}

// ReportingTimingBasis must be stored alongside reporting timestamps. Creation
// on Square's server does not prove when an offline/external payment occurred.
func (p Payment) ReportingTimingBasis() string {
	if p.Status != "COMPLETED" || p.IsOfflinePayment || p.OfflinePaymentDetails != nil || p.SourceType == "EXTERNAL" {
		return "unknown"
	}
	if p.CardDetails != nil && p.CardDetails.Timeline != nil && p.CardDetails.Timeline.CapturedAt != nil {
		return "card_capture"
	}
	if p.CreatedAt.IsZero() || p.UpdatedAt.Before(p.CreatedAt) {
		return "unknown"
	}
	switch p.SourceType {
	case "CARD", "CASH", "BANK_ACCOUNT", "WALLET", "BUY_NOW_PAY_LATER", "SQUARE_ACCOUNT":
		return "created_updated"
	}
	return "unknown"
}

// ReportingCountry supplies the merchant's country for conservative national
// phone parsing. Missing country leaves national numbers unverified.
func (c *Client) ReportingCountry(ctx context.Context, token string) (string, error) {
	var result struct {
		Merchant *struct {
			Country string `json:"country"`
		} `json:"merchant"`
	}
	if err := c.request(ctx, http.MethodGet, "/v2/merchants/me", token, nil, &result, true); err != nil {
		return "", err
	}
	if result.Merchant == nil {
		return "", ErrInvalidResponse
	}
	return result.Merchant.Country, nil
}
