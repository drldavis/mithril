package square

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

type Payment struct {
	IsOfflinePayment      bool      `json:"is_offline_payment"`
	CreatedAt             time.Time `json:"created_at"`
	SourceType            string    `json:"source_type"`
	OfflinePaymentDetails *struct {
		ClientCreatedAt time.Time `json:"client_created_at"`
	} `json:"offline_payment_details"`
	TotalMoney *struct {
		Amount   *int64 `json:"amount"`
		Currency string `json:"currency"`
	} `json:"total_money"`
	ID          string    `json:"id"`
	LocationID  string    `json:"location_id"`
	Status      string    `json:"status"`
	UpdatedAt   time.Time `json:"updated_at"`
	CustomerID  string    `json:"customer_id"`
	AmountMoney *struct {
		Amount   *int64 `json:"amount"`
		Currency string `json:"currency"`
	} `json:"amount_money"`
	CardDetails *struct {
		Timeline *struct {
			CapturedAt *time.Time `json:"captured_at"`
		} `json:"card_payment_timeline"`
	} `json:"card_details"`
}

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

func (p Payment) Validate() error {
	if p.ID == "" || p.LocationID == "" || p.UpdatedAt.IsZero() {
		return ErrInvalidResponse
	}
	switch p.Status {
	case "APPROVED", "PENDING", "COMPLETED", "CANCELED", "FAILED":
	default:
		return ErrInvalidResponse
	}
	if p.Status == "COMPLETED" && (p.AmountMoney == nil || p.AmountMoney.Amount == nil || !currencyPattern.MatchString(p.AmountMoney.Currency)) {
		return ErrInvalidResponse
	}
	if p.CardDetails != nil && p.CardDetails.Timeline != nil && p.CardDetails.Timeline.CapturedAt != nil && p.CardDetails.Timeline.CapturedAt.IsZero() {
		return ErrInvalidResponse
	}
	return nil
}

func (p Payment) CompletionTime() time.Time {
	if p.CardDetails != nil && p.CardDetails.Timeline != nil && p.CardDetails.Timeline.CapturedAt != nil {
		return p.CardDetails.Timeline.CapturedAt.UTC()
	}
	return p.UpdatedAt.UTC()
}

type PaymentPage struct {
	Payments []Payment `json:"payments"`
	Cursor   string    `json:"cursor"`
}

func (c *Client) Payments(ctx context.Context, token, location string, begin, end time.Time, cursor string) (PaymentPage, error) {
	q := url.Values{"location_id": {location}, "limit": {"100"}, "sort_field": {"UPDATED_AT"}, "sort_order": {"ASC"}, "begin_time": {"1970-01-01T00:00:00Z"}, "end_time": {end.UTC().Format(time.RFC3339Nano)}, "updated_at_begin_time": {begin.UTC().Format(time.RFC3339Nano)}, "updated_at_end_time": {end.UTC().Format(time.RFC3339Nano)}}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	var page PaymentPage
	if err := c.request(ctx, http.MethodGet, "/v2/payments?"+q.Encode(), token, nil, &page, true); err != nil {
		return page, err
	}
	for _, p := range page.Payments {
		if err := p.Validate(); err != nil {
			return PaymentPage{}, err
		}
		if p.LocationID != location || p.UpdatedAt.Before(begin) || p.UpdatedAt.After(end) {
			return PaymentPage{}, ErrInvalidResponse
		}
	}
	return page, nil
}

func (c *Client) Payment(ctx context.Context, token, id string) (Payment, error) {
	var result struct {
		Payment *Payment `json:"payment"`
	}
	if err := c.request(ctx, http.MethodGet, "/v2/payments/"+url.PathEscape(id), token, nil, &result, true); err != nil {
		return Payment{}, err
	}
	if result.Payment == nil || result.Payment.ID != id {
		return Payment{}, ErrInvalidResponse
	}
	return *result.Payment, result.Payment.Validate()
}
