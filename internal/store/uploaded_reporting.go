package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func readUploadedAccount(ctx context.Context, db DBTX, tenant uuid.UUID, lock bool) (UploadedReportingAccount, error) {
	a := UploadedReportingAccount{TenantID: tenant}
	var checkpoint, failure, published []byte
	query := `SELECT id,COALESCE(meta_ad_account_id,''),COALESCE(timezone,''),source_revision,square_checkpoint,square_last_attempt_at,square_last_complete_at,square_failure,published_report FROM reporting_accounts WHERE tenant_id=$1 AND source_kind='upload'`
	if lock {
		query += ` FOR UPDATE`
	}
	err := db.QueryRow(ctx, query, tenant).Scan(&a.ID, &a.MetaAccountID, &a.Timezone, &a.Revision, &checkpoint, &a.LastAttemptAt, &a.LastCompleteAt, &failure, &published)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	if len(checkpoint) > 0 {
		if err = json.Unmarshal(checkpoint, &a.Checkpoint); err != nil {
			return a, err
		}
		if a.Checkpoint == nil || a.Checkpoint.Version != 1 || a.Checkpoint.ConnectionID == uuid.Nil || a.Checkpoint.MerchantID == "" || a.Checkpoint.AsOf.IsZero() || a.Checkpoint.HistoryStart.After(a.Checkpoint.AsOf) {
			return a, errors.New("invalid reporting checkpoint")
		}
	}
	if len(published) > 0 {
		if err = json.Unmarshal(published, &a.Published); err != nil {
			return a, err
		}
		if a.Published == nil || a.Published.Version != 1 || a.Published.Revision > a.Revision || a.Published.ConnectionID == uuid.Nil || a.Published.MerchantID == "" || a.Published.Timezone != a.Timezone || a.Published.Currency != "USD" || a.Published.Revision < 0 || a.Published.AsOf.IsZero() || a.Published.PublishedAt.Before(a.Published.AsOf) || !validStoredPeriods(a.Published.LeadPeriods) {
			return a, errors.New("invalid published report")
		}
	}
	if len(failure) > 0 {
		if err = json.Unmarshal(failure, &a.Failure); err != nil {
			return a, err
		}
		if a.Failure == nil || a.Failure.Version != 1 || a.Failure.Revision < 0 || !validStoredFailureReason(a.Failure.Reason) {
			return a, errors.New("invalid reporting failure")
		}
	}
	return a, nil
}
func readUploadedSquare(ctx context.Context, db DBTX, tenant uuid.UUID, lock bool, snapshot *UploadedSnapshot) error {
	query := `SELECT id,credential_generation,COALESCE(external_account_id,''),status FROM provider_connections WHERE tenant_id=$1 AND provider='square'`
	if lock {
		query += ` FOR UPDATE`
	}
	err := db.QueryRow(ctx, query, tenant).Scan(&snapshot.SquareConnectionID, &snapshot.SquareGeneration, &snapshot.SquareMerchantID, &snapshot.SquareStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// UploadedSnapshot reads one database snapshot. Contact evidence is loaded only for
// preview comparison or background matching, never for dashboard requests.
func (s *ReportingStore) UploadedSnapshot(ctx context.Context, tenant uuid.UUID, matching bool) (UploadedSnapshot, error) {
	return s.readUploadedSnapshot(ctx, tenant, matching, matching)
}

// Preview compares only the uploaded source, independently of Square payment history.
func (s *ReportingStore) UploadedPreviewSnapshot(ctx context.Context, tenant uuid.UUID, kind string) (UploadedSnapshot, error) {
	return s.readUploadedSnapshot(ctx, tenant, kind == "leads", false)
}
func (s *ReportingStore) readUploadedSnapshot(ctx context.Context, tenant uuid.UUID, readLeads, readPayments bool) (UploadedSnapshot, error) {
	result := UploadedSnapshot{Imports: []ReportImportRecord{}, Leads: []ReportingLead{}, Spend: []ReportingSpend{}, Payments: []ReportingPayment{}, Results: []ReportingDailyResult{}}
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(context.Background())
	result.Account, err = readUploadedAccount(ctx, tx, tenant, false)
	if err != nil {
		return result, err
	}
	if err = readUploadedSquare(ctx, tx, tenant, false, &result); err != nil {
		return result, err
	}
	if result.Account.ID == uuid.Nil {
		return result, tx.Commit(ctx)
	}
	rows, err := tx.Query(ctx, `SELECT id,tenant_id,reporting_account_id,kind,idempotency_key,request_digest,preview_revision,parser_version,status,submitted_at,completed_at,files,summary,COALESCE(failure_code,''),NULL::bytea,NULL::bytea,''::text FROM report_imports WHERE tenant_id=$1 AND reporting_account_id=$2 ORDER BY submitted_at,id`, tenant, result.Account.ID)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		r, e := scanImport(rows)
		if e != nil {
			rows.Close()
			return result, e
		}
		result.Imports = append(result.Imports, r)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return result, err
	}
	rows, err = tx.Query(ctx, `SELECT ad_id,report_date::text,amount_minor,currency FROM meta_lead_form_daily_spend WHERE reporting_account_id=$1 ORDER BY report_date,ad_id`, result.Account.ID)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var d ReportingSpend
		if err = rows.Scan(&d.AdID, &d.Date, &d.AmountMinor, &d.Currency); err != nil {
			rows.Close()
			return result, err
		}
		result.Spend = append(result.Spend, d)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return result, err
	}
	if result.Account.Published != nil && result.Account.Published.ConnectionID == result.SquareConnectionID && result.Account.Published.MerchantID == result.SquareMerchantID {
		rows, err = tx.Query(ctx, `SELECT cohort_date::text,verified_lead_count,converted_lead_count,unverified_submission_counts,matched_revenue_minor,currency,COALESCE(revenue_unavailable_reason,'') FROM meta_lead_cohort_daily_results WHERE reporting_account_id=$1 AND square_connection_id=$2 AND square_merchant_id=$3 ORDER BY cohort_date`, result.Account.ID, result.SquareConnectionID, result.SquareMerchantID)
		if err != nil {
			return result, err
		}
		for rows.Next() {
			var d ReportingDailyResult
			var reasons []byte
			if err = rows.Scan(&d.Date, &d.Verified, &d.Converted, &reasons, &d.Revenue, &d.Currency, &d.RevenueReason); err != nil {
				rows.Close()
				return result, err
			}
			if err = json.Unmarshal(reasons, &d.Unverified); err != nil {
				rows.Close()
				return result, err
			}
			result.Results = append(result.Results, d)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return result, err
		}
	}
	if readLeads {
		rows, err = tx.Query(ctx, `SELECT lead_id,COALESCE(ad_id,''),COALESCE(form_id,''),source_status,submitted_at,observed_at,contact_ciphertext,contact_nonce,COALESCE(contact_key_version,'') FROM meta_lead_submissions WHERE reporting_account_id=$1 AND contact_format='upload_v1' ORDER BY lead_id`, result.Account.ID)
		if err != nil {
			return result, err
		}
		for rows.Next() {
			var l ReportingLead
			if err = rows.Scan(&l.ID, &l.AdID, &l.FormID, &l.Source, &l.SubmittedAt, &l.ObservedAt, &l.Contact.Ciphertext, &l.Contact.Nonce, &l.Contact.KeyID); err != nil {
				rows.Close()
				return result, err
			}
			result.Leads = append(result.Leads, l)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return result, err
		}
	}
	if readPayments {
		rows, err = tx.Query(ctx, `SELECT square_payment_id,square_location_id,COALESCE(reporting_customer_id,''),COALESCE(reporting_currency,''),COALESCE(reporting_payment_status,''),COALESCE(reporting_timing_basis,''),COALESCE(reporting_gross_amount_minor,0),amount_minor,reporting_created_at,reporting_provider_updated_at,reporting_captured_at,reporting_contact_checked_at,reporting_contact_ciphertext,reporting_contact_nonce,COALESCE(reporting_contact_key_version,'') FROM square_payments WHERE connection_id=$1 AND reporting_merchant_id=$2 ORDER BY square_payment_id`, result.SquareConnectionID, result.SquareMerchantID)
		if err != nil {
			return result, err
		}
		for rows.Next() {
			var p ReportingPayment
			if err = rows.Scan(&p.ID, &p.LocationID, &p.CustomerID, &p.Currency, &p.Status, &p.TimingBasis, &p.GrossAmount, &p.AmountMinor, &p.CreatedAt, &p.UpdatedAt, &p.CapturedAt, &p.ContactCheckedAt, &p.Contact.Ciphertext, &p.Contact.Nonce, &p.Contact.KeyID); err != nil {
				rows.Close()
				return result, err
			}
			result.Payments = append(result.Payments, p)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return result, err
		}
	}
	return result, tx.Commit(ctx)
}
func (s *ReportingStore) UploadedTenants(ctx context.Context) ([]uuid.UUID, error) {
	return New(s.db).UploadedReportingTenants(ctx)
}

func (s *ReportingStore) RecordUploadedAttempt(ctx context.Context, snapshot UploadedSnapshot, at time.Time, reason string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	current, err := readUploadedAccount(ctx, tx, snapshot.Account.TenantID, true)
	if err != nil {
		return err
	}
	var square UploadedSnapshot
	if err = readUploadedSquare(ctx, tx, snapshot.Account.TenantID, true, &square); err != nil {
		return err
	}
	if current.ID != snapshot.Account.ID || current.Revision != snapshot.Account.Revision || square.SquareConnectionID != snapshot.SquareConnectionID || square.SquareMerchantID != snapshot.SquareMerchantID {
		return ErrReportingScopeChanged
	}
	failure, err := json.Marshal(UploadedFailure{Version: 1, Revision: current.Revision, ConnectionID: square.SquareConnectionID, MerchantID: square.SquareMerchantID, Reason: reason})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE reporting_accounts SET square_last_attempt_at=$2,square_failure=$3 WHERE id=$1`, current.ID, at, failure)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (s *ReportingStore) CommitUploadedRefresh(ctx context.Context, snapshot UploadedSnapshot, generation uuid.UUID, payments []ReportingPayment, results []ReportingDailyResult, checkpoint UploadedSquareCheckpoint, header UploadedReportHeader) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	current, err := readUploadedAccount(ctx, tx, snapshot.Account.TenantID, true)
	if err != nil {
		return err
	}
	var square UploadedSnapshot
	if err = readUploadedSquare(ctx, tx, snapshot.Account.TenantID, true, &square); err != nil {
		return err
	}
	if current.ID != snapshot.Account.ID || current.Revision != snapshot.Account.Revision || current.Timezone != snapshot.Account.Timezone || square.SquareConnectionID != snapshot.SquareConnectionID || square.SquareMerchantID != snapshot.SquareMerchantID || square.SquareGeneration != generation || square.SquareStatus != "connected" {
		return ErrReportingScopeChanged
	}
	for _, p := range payments {
		if err = upsertReportingPayment(ctx, tx, square.SquareConnectionID, square.SquareMerchantID, p); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM meta_lead_cohort_daily_results WHERE reporting_account_id=$1`, current.ID)
	if err != nil {
		return err
	}
	for _, d := range results {
		reasons, e := json.Marshal(d.Unverified)
		if e != nil {
			return e
		}
		_, err = tx.Exec(ctx, `INSERT INTO meta_lead_cohort_daily_results(reporting_account_id,square_connection_id,square_merchant_id,cohort_date,verified_lead_count,converted_lead_count,unverified_submission_counts,matched_revenue_minor,currency,revenue_unavailable_reason) VALUES($1,$2,$3,$4::date,$5,$6,$7,$8,$9,NULLIF($10,''))`, current.ID, square.SquareConnectionID, square.SquareMerchantID, d.Date, d.Verified, d.Converted, reasons, d.Revenue, d.Currency, d.RevenueReason)
		if err != nil {
			return err
		}
	}
	cp, err := json.Marshal(checkpoint)
	if err != nil {
		return err
	}
	published, err := json.Marshal(header)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE reporting_accounts SET square_checkpoint=$2,published_report=$3,square_last_complete_at=$4,square_last_attempt_at=$4,square_failure=NULL,report_failure=NULL WHERE id=$1`, current.ID, cp, published, header.PublishedAt)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func validStoredPeriods(periods []UploadedPeriod) bool {
	if len(periods) == 0 {
		return false
	}
	previous := ""
	for _, period := range periods {
		start, e1 := time.Parse(time.DateOnly, period.StartDate)
		end, e2 := time.Parse(time.DateOnly, period.EndDate)
		if e1 != nil || e2 != nil || end.Before(start) || period.StartDate <= previous {
			return false
		}
		previous = period.EndDate
	}
	return true
}
func validStoredFailureReason(reason string) bool {
	switch reason {
	case "", "square_connection_required", "square_reauthorization_required", "square_refresh_failed":
		return true
	default:
		return false
	}
}
