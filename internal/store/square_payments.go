package store

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type PaymentRecord struct {
	ConnectionID uuid.UUID
	PaymentID    string
	LocationID   string
	UpdatedAt    time.Time
	CompletedAt  time.Time
	AmountMinor  int64
	Currency     string
	Eligibility  string
	Reason       *string
}

func paymentRecord(p SquarePayment) PaymentRecord {
	return PaymentRecord{ConnectionID: p.ConnectionID, PaymentID: p.SquarePaymentID, LocationID: p.SquareLocationID, UpdatedAt: p.ProviderUpdatedAt.Time, CompletedAt: p.CompletedAt.Time, AmountMinor: p.AmountMinor, Currency: p.Currency, Eligibility: p.Eligibility, Reason: textPointer(p.EligibilityReason)}
}

func readPayment(ctx context.Context, q *Queries, tenant uuid.UUID, id string) (PaymentRecord, error) {
	p, err := q.ReadSquarePayment(ctx, ReadSquarePaymentParams{TenantID: tenant, SquarePaymentID: id})
	return paymentRecord(p), squareError(err)
}

func (s *SquareStore) Payment(ctx context.Context, tenant uuid.UUID, id string) (PaymentRecord, error) {
	return readPayment(ctx, s.queries, tenant, id)
}

func (s *SquareSession) Payment(ctx context.Context, id string) (PaymentRecord, error) {
	return readPayment(ctx, s.queries, s.tenant, id)
}

func (s *SquareSession) SavePayment(ctx context.Context, p PaymentRecord) (PaymentRecord, error) {
	row, err := s.queries.SaveSquarePayment(ctx, SaveSquarePaymentParams{TenantID: s.tenant, PaymentID: p.PaymentID, LocationID: p.LocationID, ProviderUpdatedAt: nullableTimestamp(&p.UpdatedAt), CompletedAt: nullableTimestamp(&p.CompletedAt), AmountMinor: p.AmountMinor, Currency: p.Currency, Eligibility: p.Eligibility, EligibilityReason: nullableText(p.Reason)})
	return paymentRecord(row), squareError(err)
}

func (s *SquareSession) Rechecks(ctx context.Context) ([]string, error) {
	v, err := s.queries.ListSquareRechecks(ctx, s.tenant)
	return v, squareError(err)
}

func (s *SquareStore) Payments(ctx context.Context, tenant uuid.UUID, eligibility string, after time.Time, id string, limit int) ([]PaymentRecord, error) {
	rows, err := s.queries.ListSquarePayments(ctx, ListSquarePaymentsParams{TenantID: tenant, Eligibility: eligibility, HasCursor: id != "", AfterTime: nullableTimestamp(&after), AfterID: id, PageLimit: int32(limit)})
	if err != nil {
		return nil, squareError(err)
	}
	result := make([]PaymentRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, paymentRecord(row))
	}
	return result, nil
}
