package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/drldavis/mithril/internal/square"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

type SquarePayment struct {
	ConnectionID uuid.UUID `json:"connection_id"`
	PaymentID    string    `json:"square_payment_id"`
	LocationID   string    `json:"square_location_id"`
	CompletedAt  time.Time `json:"completed_at"`
	AmountMinor  int64     `json:"amount_minor"`
	Currency     string    `json:"currency"`
	Eligibility  string    `json:"eligibility"`
	Reason       *string   `json:"eligibility_reason"`
}

type paymentAssessment int

const (
	pollAssessment paymentAssessment = iota
	liveAssessment
	testAssessment
)

type PreparedSquarePayment struct {
	Payment SquarePayment
	contact square.Contact
}

func (p PreparedSquarePayment) Email() string { return p.contact.Email() }

func (p PreparedSquarePayment) Phone() string { return p.contact.Phone() }

func (p PreparedSquarePayment) String() string { return "[prepared square payment]" }

type SquarePaymentQuery struct {
	Limit               int
	Cursor, Eligibility string
}

type SquarePaymentPage struct {
	Payments   []SquarePayment
	NextCursor string
}

type squarePaymentCursor struct {
	Time time.Time
	ID   string
}

func paymentFacts(p store.PaymentRecord) SquarePayment {
	return SquarePayment{ConnectionID: p.ConnectionID, PaymentID: p.PaymentID, LocationID: p.LocationID, CompletedAt: p.CompletedAt, AmountMinor: p.AmountMinor, Currency: p.Currency, Eligibility: p.Eligibility, Reason: p.Reason}
}

func (s *SquareService) GetPayment(ctx context.Context, tenant uuid.UUID, id string) (SquarePayment, error) {
	p, err := s.store.Payment(ctx, tenant, id)
	return paymentFacts(p), squareServiceError(err)
}

func (s *SquareService) ListPayments(ctx context.Context, tenant uuid.UUID, query SquarePaymentQuery) (SquarePaymentPage, error) {
	if query.Limit == 0 {
		query.Limit = 50
	}
	if query.Limit < 1 || query.Limit > 100 {
		return SquarePaymentPage{}, ErrSquareInput
	}
	switch query.Eligibility {
	case "", "eligible", "pending", "waiting_customer", "unmatched", "ignored":
	default:
		return SquarePaymentPage{}, ErrSquareInput
	}
	var cursor squarePaymentCursor
	if query.Cursor != "" {
		if len(query.Cursor) > 2048 {
			return SquarePaymentPage{}, ErrSquareInput
		}
		data, err := base64.RawURLEncoding.DecodeString(query.Cursor)
		if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.Time.IsZero() || cursor.ID == "" {
			return SquarePaymentPage{}, ErrSquareInput
		}
	}
	rows, err := s.store.Payments(ctx, tenant, query.Eligibility, cursor.Time, cursor.ID, query.Limit+1)
	if err != nil {
		return SquarePaymentPage{}, squareServiceError(err)
	}
	page := SquarePaymentPage{Payments: make([]SquarePayment, 0, min(len(rows), query.Limit))}
	if len(rows) > query.Limit {
		last := rows[query.Limit-1]
		data, _ := json.Marshal(squarePaymentCursor{Time: last.CompletedAt, ID: last.PaymentID})
		page.NextCursor = base64.RawURLEncoding.EncodeToString(data)
		rows = rows[:query.Limit]
	}
	for _, row := range rows {
		page.Payments = append(page.Payments, paymentFacts(row))
	}
	return page, nil
}

func (s *SquareService) ActivateTracking(ctx context.Context, tenant uuid.UUID) (time.Time, error) {
	var start time.Time
	err := s.store.WithTenantSession(ctx, tenant, true, func(session *store.SquareSession) error {
		conn, err := session.Connection(ctx)
		if errors.Is(err, store.ErrSquareNotFound) {
			return ErrSquareNotReady
		}
		if err != nil {
			return err
		}
		if conn.Status != "connected" {
			return ErrSquareNotReady
		}
		start, err = session.Activate(ctx, s.now().UTC())
		return err
	})
	return start, squareServiceError(err)
}

func (s *SquareService) PreparePayment(ctx context.Context, tenant uuid.UUID, id string) (PreparedSquarePayment, error) {
	return s.prepare(ctx, tenant, id, liveAssessment)
}

func (s *SquareService) PrepareTestPayment(ctx context.Context, tenant uuid.UUID, id string) (PreparedSquarePayment, error) {
	return s.prepare(ctx, tenant, id, testAssessment)
}

func (s *SquareService) prepare(ctx context.Context, tenant uuid.UUID, id string, mode paymentAssessment) (PreparedSquarePayment, error) {
	var result PreparedSquarePayment
	forTest := mode == testAssessment
	if id == "" {
		return result, ErrSquareInput
	}
	err := s.store.WithTenantSession(ctx, tenant, true, func(session *store.SquareSession) error {
		connection, err := session.Connection(ctx)
		if err != nil {
			return err
		}
		if forTest && connection.TrackingStartedAt != nil {
			return ErrSquareNotReady
		}
		if !forTest {
			if _, err := session.Payment(ctx, id); err != nil {
				return err
			}
		}
		access, err := s.access(ctx, session, tenant)
		if err != nil {
			return err
		}
		var payment square.Payment
		if err = access.call(ctx, func(token string) error {
			var err error
			payment, err = s.client.Payment(ctx, token, id)
			return err
		}); err != nil {
			if !forTest {
				if stored, readErr := session.Payment(ctx, id); readErr == nil && stored.Eligibility != "ignored" {
					setOutcome(&stored, "pending", "customer_lookup_pending")
					if _, saveErr := session.SavePayment(ctx, stored); saveErr != nil {
						return saveErr
					}
				}
			}
			return err
		}
		if forTest && payment.Status != "COMPLETED" {
			return ErrSquareNotReady
		}
		result, err = s.assess(ctx, access, connection, payment, mode)
		return err
	})
	return result, squareServiceError(err)
}

func setOutcome(p *store.PaymentRecord, state, reason string) {
	p.Eligibility = state
	p.Reason = nil
	if reason != "" {
		p.Reason = &reason
	}
}

func (s *SquareService) assess(ctx context.Context, access *squareAccess, connection store.SquareConnection, payment square.Payment, mode paymentAssessment) (PreparedSquarePayment, error) {
	if err := payment.Validate(); err != nil {
		return PreparedSquarePayment{}, ErrSquareUnavailable
	}
	stored, err := access.session.Payment(ctx, payment.ID)
	exists := err == nil
	if err != nil && !errors.Is(err, store.ErrSquareNotFound) {
		return PreparedSquarePayment{}, err
	}
	if exists && payment.UpdatedAt.Before(stored.UpdatedAt) {
		if mode != pollAssessment {
			return PreparedSquarePayment{}, ErrSquareUnavailable
		}
		return PreparedSquarePayment{}, errStaleSquareObservation
	}
	if !exists && payment.Status != "COMPLETED" {
		return PreparedSquarePayment{}, nil
	}
	if !exists {
		stored = store.PaymentRecord{PaymentID: payment.ID, CompletedAt: payment.CompletionTime()}
	}
	stored.LocationID = payment.LocationID
	stored.UpdatedAt = payment.UpdatedAt
	if payment.Status == "COMPLETED" {
		stored.AmountMinor = *payment.AmountMoney.Amount
		stored.Currency = payment.AmountMoney.Currency
	}
	setOutcome(&stored, "pending", "customer_lookup_pending")
	switch {
	case payment.Status != "COMPLETED":
		setOutcome(&stored, "ignored", "payment_not_completed")
	case connection.TrackingStartedAt == nil:
		setOutcome(&stored, "ignored", "tracking_inactive")
	case stored.CompletedAt.Before(*connection.TrackingStartedAt):
		setOutcome(&stored, "ignored", "before_tracking_start")
	}
	stored, err = access.session.SavePayment(ctx, stored)
	if err != nil {
		return PreparedSquarePayment{}, err
	}
	result := PreparedSquarePayment{Payment: paymentFacts(stored)}
	if stored.Eligibility == "ignored" && mode != testAssessment {
		return result, nil
	}
	reason := "customer_not_linked"
	if payment.CustomerID != "" {
		reason = "no_usable_customer_identifier"
		err = access.call(ctx, func(token string) error {
			var err error
			result.contact, err = s.client.Customer(ctx, token, payment.CustomerID)
			return err
		})
		if err != nil {
			return result, err
		}
	}
	hasContact := strings.TrimSpace(result.contact.Email()) != "" || strings.TrimSpace(result.contact.Phone()) != ""
	if mode == testAssessment {
		if !hasContact {
			return PreparedSquarePayment{Payment: result.Payment}, ErrSquareNotReady
		}
		return result, nil
	}
	if hasContact {
		setOutcome(&stored, "eligible", "")
	} else if s.now().Before(stored.CompletedAt.Add(7 * 24 * time.Hour)) {
		setOutcome(&stored, "waiting_customer", reason)
	} else {
		setOutcome(&stored, "unmatched", reason)
	}
	stored, err = access.session.SavePayment(ctx, stored)
	result.Payment = paymentFacts(stored)
	return result, err
}
