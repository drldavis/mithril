package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrReportingScopeChanged = errors.New("reporting scope changed")

type ReportingScope struct {
	MetaConnectionID              uuid.UUID
	AccountID, Timezone, Currency string
	SquareConnectionID            uuid.UUID
	MerchantID                    string
}

func (s ReportingScope) Ready() bool {
	return s.MetaConnectionID != uuid.Nil && s.SquareConnectionID != uuid.Nil && s.AccountID != "" && s.MerchantID != "" && s.Timezone != "" && s.Currency != ""
}

type ReportingCheckpoint struct {
	Version                                  int
	Scope                                    ReportingScope
	LeadStart, LeadEnd, SpendStart, SpendEnd string
	HistoryStart, AsOf                       time.Time
	Locations                                []string
}
type ReportingState struct {
	Scope                            ReportingScope
	MetaGeneration, SquareGeneration uuid.UUID
	MetaStatus, SquareStatus         string
	MetaExpiresAt, SquareExpiresAt   *time.Time
	Checkpoint                       *ReportingCheckpoint
	LastCompleteAt, LastAttemptAt    *time.Time
	FailureReason                    string
	FailureScope                     *ReportingScope
}

func (s ReportingState) HasComplete() bool {
	return s.Checkpoint != nil && s.Checkpoint.Version == 1 && s.Checkpoint.Scope == s.Scope && s.LastCompleteAt != nil
}

type ReportingLead struct {
	ID, AdID, FormID, Source string
	SubmittedAt, ObservedAt  time.Time
	Contact                  credentials.Sealed
}
type ReportingPayment struct {
	ID, LocationID, CustomerID, Currency, Status, TimingBasis string
	GrossAmount, AmountMinor                                  int64
	CreatedAt, UpdatedAt, ContactCheckedAt                    time.Time
	CapturedAt                                                *time.Time
	Contact                                                   credentials.Sealed
}
type ReportingSpend struct {
	AdID, FormID, Date, Currency string
	AmountMinor                  int64
	ObservedAt                   time.Time
}
type ReportingDailyResult struct {
	Date, Currency      string
	Verified, Converted int64
	Unverified          map[string]int64
	Revenue             *int64
	RevenueReason       string
}
type ReportingInputs struct {
	Leads    []ReportingLead
	Payments []ReportingPayment
}
type ReportingReport struct {
	State   ReportingState
	Spend   []ReportingSpend
	Results []ReportingDailyResult
}
type CompleteReportingRefresh struct {
	State                              ReportingState
	Checkpoint                         ReportingCheckpoint
	Inputs                             ReportingInputs
	Spend                              []ReportingSpend
	Results                            []ReportingDailyResult
	SpendReplaceStart, SpendReplaceEnd string
	CompletedAt                        time.Time
}
type reportingDatabase interface {
	DBTX
	Begin(context.Context) (pgx.Tx, error)
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

type ReportingStore struct {
	pool *pgxpool.Pool
	db   reportingDatabase
}

func NewReportingStore(pool *pgxpool.Pool) *ReportingStore {
	return &ReportingStore{pool: pool, db: pool}
}
func (s *ReportingStore) Tenants(ctx context.Context) ([]uuid.UUID, error) {
	return New(s.db).ReportingTenants(ctx)
}

func readReportingState(ctx context.Context, db DBTX, tenant uuid.UUID, lock bool) (ReportingState, error) {
	if lock {
		rows, err := db.Query(ctx, `SELECT id FROM provider_connections WHERE tenant_id=$1 ORDER BY provider FOR UPDATE`, tenant)
		if err != nil {
			return ReportingState{}, err
		}
		for rows.Next() {
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return ReportingState{}, err
		}
	}
	query := `SELECT m.id,m.credential_generation,m.status,m.credentials_expires_at,
 COALESCE(m.meta_ad_account_id,''),COALESCE(m.meta_ad_account_timezone,''),COALESCE(m.meta_ad_account_currency,''),
 COALESCE(s.id,'00000000-0000-0000-0000-000000000000'::uuid),COALESCE(s.credential_generation,'00000000-0000-0000-0000-000000000000'::uuid),COALESCE(s.status,'disconnected'),s.credentials_expires_at,COALESCE(s.external_account_id,''),
 m.meta_reporting_checkpoint,m.meta_reporting_last_complete_at,m.meta_reporting_last_attempt_at,
 COALESCE(m.meta_reporting_failure_reason,''),m.meta_reporting_failure_scope
 FROM provider_connections m LEFT JOIN provider_connections s ON s.tenant_id=m.tenant_id AND s.provider='square'
 WHERE m.tenant_id=$1 AND m.provider='meta'`
	var state ReportingState
	var checkpoint, failure []byte
	var lastComplete, lastAttempt pgtype.Timestamptz
	err := db.QueryRow(ctx, query, tenant).Scan(&state.Scope.MetaConnectionID, &state.MetaGeneration, &state.MetaStatus, &state.MetaExpiresAt,
		&state.Scope.AccountID, &state.Scope.Timezone, &state.Scope.Currency, &state.Scope.SquareConnectionID, &state.SquareGeneration, &state.SquareStatus, &state.SquareExpiresAt, &state.Scope.MerchantID,
		&checkpoint, &lastComplete, &lastAttempt, &state.FailureReason, &failure)
	if errors.Is(err, pgx.ErrNoRows) {
		return ReportingState{}, nil
	}
	if err != nil {
		return ReportingState{}, err
	}
	state.LastCompleteAt = timestampPointer(lastComplete)
	state.LastAttemptAt = timestampPointer(lastAttempt)
	if len(checkpoint) > 0 {
		if err = json.Unmarshal(checkpoint, &state.Checkpoint); err != nil {
			return ReportingState{}, err
		}
	}
	if len(failure) > 0 {
		if err = json.Unmarshal(failure, &state.FailureScope); err != nil {
			return ReportingState{}, err
		}
	}
	return state, nil
}
func (s *ReportingStore) State(ctx context.Context, tenant uuid.UUID) (ReportingState, error) {
	return readReportingState(ctx, s.db, tenant, false)
}

func (s *ReportingStore) ReadMatchingInputs(ctx context.Context, tenant uuid.UUID, scope ReportingScope) (ReportingInputs, error) {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ReportingInputs{}, err
	}
	defer tx.Rollback(context.Background())
	state, err := readReportingState(ctx, tx, tenant, false)
	if err != nil {
		return ReportingInputs{}, err
	}
	if state.Scope != scope {
		return ReportingInputs{}, ErrReportingScopeChanged
	}
	q := New(tx)
	result := ReportingInputs{}
	leads, err := q.ReadReportingLeads(ctx, ReadReportingLeadsParams{TenantID: tenant, AdAccountID: nullableText(&scope.AccountID)})
	if err != nil {
		return result, err
	}
	payments, err := q.ReadReportingPayments(ctx, ReadReportingPaymentsParams{TenantID: tenant, ReportingMerchantID: nullableText(&scope.MerchantID)})
	if err != nil {
		return result, err
	}
	if len(leads)+len(payments) > 100000 {
		return result, errors.New("reporting input limit exceeded")
	}
	for _, l := range leads {
		result.Leads = append(result.Leads, ReportingLead{ID: l.LeadID, AdID: l.AdID.String, FormID: l.FormID.String, Source: l.SourceStatus, SubmittedAt: l.SubmittedAt.Time, ObservedAt: l.ObservedAt.Time, Contact: credentials.Sealed{Ciphertext: l.ContactCiphertext, Nonce: l.ContactNonce, KeyID: l.ContactKeyVersion.String}})
	}
	for _, p := range payments {
		result.Payments = append(result.Payments, ReportingPayment{ID: p.SquarePaymentID, LocationID: p.SquareLocationID, CustomerID: p.ReportingCustomerID.String, Currency: p.ReportingCurrency.String, Status: p.ReportingPaymentStatus.String, TimingBasis: p.ReportingTimingBasis.String, GrossAmount: p.ReportingGrossAmountMinor.Int64, AmountMinor: p.AmountMinor, CreatedAt: p.ReportingCreatedAt.Time, UpdatedAt: p.ReportingProviderUpdatedAt.Time, CapturedAt: timestampPointer(p.ReportingCapturedAt), ContactCheckedAt: p.ReportingContactCheckedAt.Time, Contact: credentials.Sealed{Ciphertext: p.ReportingContactCiphertext, Nonce: p.ReportingContactNonce, KeyID: p.ReportingContactKeyVersion.String}})
	}
	return result, tx.Commit(ctx)
}

func (s *ReportingStore) ReadCompleteReport(ctx context.Context, tenant uuid.UUID) (ReportingReport, error) {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ReportingReport{}, err
	}
	defer tx.Rollback(context.Background())
	state, err := readReportingState(ctx, tx, tenant, false)
	if err != nil {
		return ReportingReport{}, err
	}
	report := ReportingReport{State: state}
	if state.HasComplete() {
		q := New(tx)
		spend, err := q.ReadReportingSpend(ctx, ReadReportingSpendParams{TenantID: tenant, AdAccountID: nullableText(&state.Scope.AccountID)})
		if err != nil {
			return report, err
		}
		for _, row := range spend {
			report.Spend = append(report.Spend, ReportingSpend{AdID: row.AdID, FormID: row.FormID.String, Date: row.ReportDate.Time.Format(time.DateOnly), Currency: row.Currency, AmountMinor: row.AmountMinor, ObservedAt: row.ObservedAt.Time})
		}
		results, err := q.ReadReportingResults(ctx, ReadReportingResultsParams{TenantID: tenant, AdAccountID: nullableText(&state.Scope.AccountID), SquareConnectionID: state.Scope.SquareConnectionID, SquareMerchantID: state.Scope.MerchantID})
		if err != nil {
			return report, err
		}
		for _, row := range results {
			daily := ReportingDailyResult{Date: row.CohortDate.Time.Format(time.DateOnly), Currency: row.Currency, Verified: row.VerifiedLeadCount, Converted: row.ConvertedLeadCount, RevenueReason: row.RevenueUnavailableReason.String}
			if row.MatchedRevenueMinor.Valid {
				v := row.MatchedRevenueMinor.Int64
				daily.Revenue = &v
			}
			if err := json.Unmarshal(row.UnverifiedSubmissionCounts, &daily.Unverified); err != nil {
				return report, err
			}
			report.Results = append(report.Results, daily)
		}
	}
	return report, tx.Commit(ctx)
}

func (s *ReportingStore) RecordFailedAttempt(ctx context.Context, tenant uuid.UUID, expected ReportingState, at time.Time, reason string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	state, err := readReportingState(ctx, tx, tenant, true)
	if err != nil {
		return err
	}
	if state.Scope != expected.Scope || state.MetaGeneration != expected.MetaGeneration {
		return ErrReportingScopeChanged
	}
	scope, err := json.Marshal(state.Scope)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE provider_connections SET meta_reporting_last_attempt_at=$2,meta_reporting_failure_reason=$3,meta_reporting_failure_scope=$4 WHERE id=$1`, state.Scope.MetaConnectionID, at, reason, scope)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *ReportingStore) CommitCompleteRefresh(ctx context.Context, tenant uuid.UUID, refresh CompleteReportingRefresh) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	state, err := readReportingState(ctx, tx, tenant, true)
	if err != nil {
		return err
	}
	if state.Scope != refresh.State.Scope || state.MetaGeneration != refresh.State.MetaGeneration || state.SquareGeneration != refresh.State.SquareGeneration || state.MetaStatus != "connected" || state.SquareStatus != "connected" || refresh.Checkpoint.Scope != state.Scope ||
		(state.MetaExpiresAt != nil && !state.MetaExpiresAt.After(refresh.CompletedAt)) ||
		(state.SquareExpiresAt != nil && !state.SquareExpiresAt.After(refresh.CompletedAt)) {
		return ErrReportingScopeChanged
	}
	scope := state.Scope
	var reportingAccount uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO reporting_accounts(tenant_id,source_kind,legacy_meta_connection_id,meta_ad_account_id,timezone,currency)
 VALUES($1,'meta_api',$2,$3,$4,$5) ON CONFLICT(legacy_meta_connection_id,meta_ad_account_id) WHERE source_kind='meta_api'
 DO UPDATE SET timezone=EXCLUDED.timezone,currency=EXCLUDED.currency RETURNING id`, tenant, scope.MetaConnectionID, scope.AccountID, scope.Timezone, scope.Currency).Scan(&reportingAccount)
	if err != nil {
		return err
	}
	for _, l := range refresh.Inputs.Leads {
		_, err = tx.Exec(ctx, `INSERT INTO meta_lead_submissions(connection_id,ad_account_id,lead_id,ad_id,form_id,submitted_at,source_status,contact_ciphertext,contact_nonce,contact_key_version,observed_at,reporting_account_id) VALUES($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6,$7,$8,$9,NULLIF($10,''),$11,$12)
  ON CONFLICT(reporting_account_id,lead_id) DO UPDATE SET ad_id=EXCLUDED.ad_id,form_id=EXCLUDED.form_id,submitted_at=EXCLUDED.submitted_at,source_status=EXCLUDED.source_status,contact_ciphertext=EXCLUDED.contact_ciphertext,contact_nonce=EXCLUDED.contact_nonce,contact_key_version=EXCLUDED.contact_key_version,observed_at=EXCLUDED.observed_at`, scope.MetaConnectionID, scope.AccountID, l.ID, l.AdID, l.FormID, l.SubmittedAt, l.Source, l.Contact.Ciphertext, l.Contact.Nonce, l.Contact.KeyID, l.ObservedAt, reportingAccount)
		if err != nil {
			return err
		}
	}
	for _, p := range refresh.Inputs.Payments {
		if err = upsertReportingPayment(ctx, tx, scope.SquareConnectionID, scope.MerchantID, p); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM meta_lead_form_daily_spend WHERE connection_id=$1 AND ad_account_id=$2 AND report_date BETWEEN $3::date AND $4::date`, scope.MetaConnectionID, scope.AccountID, refresh.SpendReplaceStart, refresh.SpendReplaceEnd)
	if err != nil {
		return err
	}
	for _, d := range refresh.Spend {
		_, err = tx.Exec(ctx, `INSERT INTO meta_lead_form_daily_spend(connection_id,ad_account_id,ad_id,form_id,report_date,amount_minor,currency,observed_at,reporting_account_id) VALUES($1,$2,$3,$4,$5::date,$6,$7,$8,$9) ON CONFLICT(reporting_account_id,ad_id,report_date) DO UPDATE SET form_id=EXCLUDED.form_id,amount_minor=EXCLUDED.amount_minor,currency=EXCLUDED.currency,observed_at=EXCLUDED.observed_at`, scope.MetaConnectionID, scope.AccountID, d.AdID, d.FormID, d.Date, d.AmountMinor, d.Currency, d.ObservedAt, reportingAccount)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM meta_lead_cohort_daily_results WHERE connection_id=$1 AND ad_account_id=$2 AND square_connection_id=$3 AND square_merchant_id=$4`, scope.MetaConnectionID, scope.AccountID, scope.SquareConnectionID, scope.MerchantID)
	if err != nil {
		return err
	}
	for _, d := range refresh.Results {
		reasons, err := json.Marshal(d.Unverified)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO meta_lead_cohort_daily_results(connection_id,ad_account_id,square_connection_id,square_merchant_id,cohort_date,verified_lead_count,converted_lead_count,unverified_submission_counts,matched_revenue_minor,currency,revenue_unavailable_reason,reporting_account_id) VALUES($1,$2,$3,$4,$5::date,$6,$7,$8,$9,$10,NULLIF($11,''),$12)`, scope.MetaConnectionID, scope.AccountID, scope.SquareConnectionID, scope.MerchantID, d.Date, d.Verified, d.Converted, reasons, d.Revenue, d.Currency, d.RevenueReason, reportingAccount)
		if err != nil {
			return err
		}
	}
	checkpoint, err := json.Marshal(refresh.Checkpoint)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE provider_connections SET meta_reporting_checkpoint=$2,meta_reporting_last_complete_at=$3,meta_reporting_last_attempt_at=$3,meta_reporting_failure_reason=NULL,meta_reporting_failure_scope=NULL WHERE id=$1`, scope.MetaConnectionID, checkpoint, refresh.CompletedAt)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func upsertReportingPayment(ctx context.Context, db DBTX, connection uuid.UUID, merchant string, p ReportingPayment) error {
	_, err := db.Exec(ctx, `INSERT INTO square_payments(connection_id,square_payment_id,square_location_id,provider_updated_at,amount_minor,currency,completed_at,eligibility,
   reporting_merchant_id,reporting_customer_id,reporting_gross_amount_minor,reporting_currency,reporting_created_at,reporting_captured_at,reporting_provider_updated_at,reporting_payment_status,reporting_timing_basis,reporting_contact_ciphertext,reporting_contact_nonce,reporting_contact_key_version,reporting_contact_checked_at)
   VALUES($1,$2,$3,$4::timestamptz,$17,$6,COALESCE($7::timestamptz,$4::timestamptz),'reporting_only',$8,NULLIF($9,''),$5,$6,$10,$7::timestamptz,$4::timestamptz,$11,$12,$13,$14,NULLIF($15,''),$16)
   ON CONFLICT(connection_id,square_payment_id) DO UPDATE SET reporting_merchant_id=EXCLUDED.reporting_merchant_id,reporting_customer_id=EXCLUDED.reporting_customer_id,reporting_gross_amount_minor=EXCLUDED.reporting_gross_amount_minor,reporting_currency=EXCLUDED.reporting_currency,reporting_created_at=EXCLUDED.reporting_created_at,reporting_captured_at=EXCLUDED.reporting_captured_at,reporting_provider_updated_at=EXCLUDED.reporting_provider_updated_at,reporting_payment_status=EXCLUDED.reporting_payment_status,reporting_timing_basis=EXCLUDED.reporting_timing_basis,reporting_contact_ciphertext=EXCLUDED.reporting_contact_ciphertext,reporting_contact_nonce=EXCLUDED.reporting_contact_nonce,reporting_contact_key_version=EXCLUDED.reporting_contact_key_version,reporting_contact_checked_at=EXCLUDED.reporting_contact_checked_at`, connection, p.ID, p.LocationID, p.UpdatedAt, p.GrossAmount, p.Currency, p.CapturedAt, merchant, p.CustomerID, p.CreatedAt, p.Status, p.TimingBasis, p.Contact.Ciphertext, p.Contact.Nonce, p.Contact.KeyID, p.ContactCheckedAt, p.AmountMinor)
	return err
}
