package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrImportNotFound = errors.New("import not found")
var ErrImportConflict = errors.New("import idempotency conflict")

type UploadedPeriod struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}
type ImportDiagnostic struct {
	Code    string  `json:"code"`
	Message string  `json:"message"`
	Row     *int    `json:"row"`
	Column  *string `json:"column"`
}
type ImportFile struct {
	Index        int                `json:"file_index"`
	Filename     string             `json:"filename"`
	RowCount     int                `json:"row_count"`
	StartDate    *string            `json:"start_date"`
	EndDate      *string            `json:"end_date"`
	PeriodSource *string            `json:"period_source"`
	Errors       []ImportDiagnostic `json:"errors"`
	Warnings     []ImportDiagnostic `json:"warnings"`
	Digest       string             `json:"-"`
	AccountID    string             `json:"-"`
	SourceIDs    []string           `json:"-"`
}

// ImportFileEvidence keeps internal provenance out of the public file response.
type ImportFileEvidence struct {
	ImportFile
	ByteDigest     string   `json:"byte_digest"`
	MetaAccountID  string   `json:"meta_account_id,omitempty"`
	SourceIdentity []string `json:"source_identity"`
}
type ImportSummary struct {
	New              *int           `json:"new_records"`
	Updated          *int           `json:"updated_records"`
	Unchanged        *int           `json:"unchanged_records"`
	Excluded         *int           `json:"excluded_records"`
	ExcludedByReason map[string]int `json:"excluded_by_reason"`
}
type ReportImportRecord struct {
	ID                                  uuid.UUID            `json:"id"`
	Kind                                string               `json:"kind"`
	Status                              string               `json:"status"`
	SubmittedAt                         time.Time            `json:"submitted_at"`
	CompletedAt                         *time.Time           `json:"completed_at"`
	Files                               []ImportFile         `json:"files"`
	Summary                             ImportSummary        `json:"summary"`
	Failure                             *string              `json:"failure"`
	TenantID, AccountID, IdempotencyKey uuid.UUID            `json:"-"`
	Digest                              []byte               `json:"-"`
	PreviewRevision                     int64                `json:"-"`
	ParserVersion                       int                  `json:"-"`
	Payload                             credentials.Sealed   `json:"-"`
	Evidence                            []ImportFileEvidence `json:"-"`
}
type UploadedSquareCheckpoint struct {
	Version            int
	ConnectionID       uuid.UUID
	MerchantID         string
	HistoryStart, AsOf time.Time
	Locations          []string
}
type UploadedReportHeader struct {
	Version            int
	Revision           int64
	Timezone, Currency string
	ConnectionID       uuid.UUID
	MerchantID         string
	AsOf, PublishedAt  time.Time
	LeadPeriods        []UploadedPeriod
}
type UploadedFailure struct {
	Version            int
	Revision           int64
	ConnectionID       uuid.UUID
	MerchantID, Reason string
}
type UploadedReportingAccount struct {
	ID, TenantID                  uuid.UUID
	MetaAccountID, Timezone       string
	Revision                      int64
	Checkpoint                    *UploadedSquareCheckpoint
	LastAttemptAt, LastCompleteAt *time.Time
	Failure                       *UploadedFailure
	Published                     *UploadedReportHeader
}
type UploadedSnapshot struct {
	Account                              UploadedReportingAccount
	SquareConnectionID, SquareGeneration uuid.UUID
	SquareMerchantID, SquareStatus       string
	Imports                              []ReportImportRecord
	Leads                                []ReportingLead
	Spend                                []ReportingSpend
	Payments                             []ReportingPayment
	Results                              []ReportingDailyResult
}

const importColumns = `id,tenant_id,reporting_account_id,kind,idempotency_key,request_digest,preview_revision,parser_version,status,submitted_at,completed_at,files,summary,COALESCE(failure_code,''),payload_ciphertext,payload_nonce,COALESCE(payload_key_version,'')`

func scanImport(row pgx.Row) (ReportImportRecord, error) {
	var r ReportImportRecord
	var files, summary []byte
	var failure string
	err := row.Scan(&r.ID, &r.TenantID, &r.AccountID, &r.Kind, &r.IdempotencyKey, &r.Digest, &r.PreviewRevision, &r.ParserVersion, &r.Status, &r.SubmittedAt, &r.CompletedAt, &files, &summary, &failure, &r.Payload.Ciphertext, &r.Payload.Nonce, &r.Payload.KeyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrImportNotFound
	}
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(files, &r.Evidence); err != nil {
		return r, err
	}
	if err = json.Unmarshal(summary, &r.Summary); err != nil {
		return r, err
	}
	r.SubmittedAt = r.SubmittedAt.UTC()
	if r.CompletedAt != nil {
		at := r.CompletedAt.UTC()
		r.CompletedAt = &at
	}
	r.Files = make([]ImportFile, 0, len(r.Evidence))
	for _, f := range r.Evidence {
		r.Files = append(r.Files, f.ImportFile)
	}
	if failure != "" {
		r.Failure = &failure
	}
	return r, nil
}
func (s *ReportingStore) Import(ctx context.Context, tenant, id uuid.UUID) (ReportImportRecord, error) {
	return scanImport(s.db.QueryRow(ctx, `SELECT `+importColumns+` FROM report_imports WHERE tenant_id=$1 AND id=$2`, tenant, id))
}
func (s *ReportingStore) ImportByKey(ctx context.Context, tenant, key uuid.UUID) (ReportImportRecord, error) {
	return scanImport(s.db.QueryRow(ctx, `SELECT `+importColumns+` FROM report_imports WHERE tenant_id=$1 AND idempotency_key=$2`, tenant, key))
}

func (s *ReportingStore) AcceptImport(ctx context.Context, r ReportImportRecord, timezone, metaAccountID string) (ReportImportRecord, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return r, err
	}
	defer tx.Rollback(context.Background())
	// Serialize first-account creation and idempotent acceptance for this tenant.
	if _, err = tx.Exec(ctx, `SELECT id FROM tenants WHERE id=$1 FOR UPDATE`, r.TenantID); err != nil {
		return r, err
	}
	existing, err := scanImport(tx.QueryRow(ctx, `SELECT `+importColumns+` FROM report_imports WHERE tenant_id=$1 AND idempotency_key=$2`, r.TenantID, r.IdempotencyKey))
	if err == nil {
		if !equalDigest(existing.Digest, r.Digest) {
			return r, ErrImportConflict
		}
		return existing, tx.Commit(ctx)
	}
	if !errors.Is(err, ErrImportNotFound) {
		return r, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO reporting_accounts(id,tenant_id,source_kind,timezone,currency,meta_ad_account_id) VALUES($1,$2,'upload',$3,'USD',NULLIF($4,'')) ON CONFLICT(tenant_id) WHERE source_kind='upload' DO NOTHING`, r.AccountID, r.TenantID, timezone, metaAccountID)
	if err != nil {
		return r, err
	}
	var id uuid.UUID
	var revision int64
	var zone, account string
	err = tx.QueryRow(ctx, `SELECT id,source_revision,COALESCE(timezone,''),COALESCE(meta_ad_account_id,'') FROM reporting_accounts WHERE tenant_id=$1 AND source_kind='upload' FOR UPDATE`, r.TenantID).Scan(&id, &revision, &zone, &account)
	if err != nil {
		return r, err
	}
	if revision != r.PreviewRevision || zone != timezone || (account != "" && metaAccountID != "" && account != metaAccountID) {
		return r, ErrReportingScopeChanged
	}
	r.AccountID = id
	files, err := json.Marshal(r.Evidence)
	if err != nil {
		return r, err
	}
	summary, err := json.Marshal(r.Summary)
	if err != nil {
		return r, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO report_imports(id,tenant_id,reporting_account_id,kind,idempotency_key,request_digest,preview_revision,parser_version,status,submitted_at,files,summary,payload_ciphertext,payload_nonce,payload_key_version) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'queued',$9,$10,$11,$12,$13,$14)`, r.ID, r.TenantID, r.AccountID, r.Kind, r.IdempotencyKey, r.Digest, r.PreviewRevision, r.ParserVersion, r.SubmittedAt, files, summary, r.Payload.Ciphertext, r.Payload.Nonce, r.Payload.KeyID)
	if err != nil {
		return r, err
	}
	return r, tx.Commit(ctx)
}
func equalDigest(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var different byte
	for i := range a {
		different |= a[i] ^ b[i]
	}
	return different == 0
}

func (s *ReportingStore) PendingImportTenants(ctx context.Context) ([]uuid.UUID, error) {
	return New(s.db).PendingReportImportTenants(ctx)
}
func (s *ReportingStore) NextImport(ctx context.Context, tenant uuid.UUID) (ReportImportRecord, error) {
	return scanImport(s.db.QueryRow(ctx, `SELECT `+importColumns+` FROM report_imports WHERE tenant_id=$1 AND status IN ('queued','processing') ORDER BY submitted_at,id LIMIT 1`, tenant))
}
func (s *ReportingStore) StartImport(ctx context.Context, tenant, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE report_imports SET status='processing' WHERE tenant_id=$1 AND id=$2 AND status='queued'`, tenant, id)
	return err
}
func (s *ReportingStore) FailImport(ctx context.Context, tenant, id uuid.UUID, at time.Time, reason string) error {
	_, err := s.db.Exec(ctx, `UPDATE report_imports SET status='failed',completed_at=$3,failure_code=$4,payload_ciphertext=NULL,payload_nonce=NULL,payload_key_version=NULL WHERE tenant_id=$1 AND id=$2 AND status IN ('queued','processing')`, tenant, id, at, reason)
	return err
}
func (s *ReportingStore) CommitImport(ctx context.Context, r ReportImportRecord, leads []ReportingLead, spend []ReportingSpend, metaAccountID string, at time.Time) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var revision int64
	var account string
	err = tx.QueryRow(ctx, `SELECT source_revision,COALESCE(meta_ad_account_id,'') FROM reporting_accounts WHERE tenant_id=$1 AND id=$2 AND source_kind='upload' FOR UPDATE`, r.TenantID, r.AccountID).Scan(&revision, &account)
	if err != nil {
		return err
	}
	current, err := scanImport(tx.QueryRow(ctx, `SELECT `+importColumns+` FROM report_imports WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, r.TenantID, r.ID))
	if err != nil {
		return err
	}
	if current.Status == "succeeded" {
		return tx.Commit(ctx)
	}
	if current.Status != "processing" || revision != r.PreviewRevision || (account != "" && metaAccountID != "" && account != metaAccountID) {
		return ErrReportingScopeChanged
	}
	for _, l := range leads {
		_, err = tx.Exec(ctx, `INSERT INTO meta_lead_submissions(reporting_account_id,last_import_id,contact_format,lead_id,ad_id,form_id,submitted_at,source_status,contact_ciphertext,contact_nonce,contact_key_version,observed_at) VALUES($1,$2,'upload_v1',$3,NULLIF($4,''),NULLIF($5,''),$6,$7,$8,$9,$10,$11) ON CONFLICT(reporting_account_id,lead_id) DO UPDATE SET last_import_id=EXCLUDED.last_import_id,ad_id=EXCLUDED.ad_id,form_id=EXCLUDED.form_id,submitted_at=EXCLUDED.submitted_at,source_status=EXCLUDED.source_status,contact_ciphertext=EXCLUDED.contact_ciphertext,contact_nonce=EXCLUDED.contact_nonce,contact_key_version=EXCLUDED.contact_key_version,observed_at=EXCLUDED.observed_at`, r.AccountID, r.ID, l.ID, l.AdID, l.FormID, l.SubmittedAt, l.Source, l.Contact.Ciphertext, l.Contact.Nonce, l.Contact.KeyID, at)
		if err != nil {
			return err
		}
	}
	for _, d := range spend {
		_, err = tx.Exec(ctx, `INSERT INTO meta_lead_form_daily_spend(reporting_account_id,last_import_id,ad_id,report_date,amount_minor,currency,observed_at) VALUES($1,$2,$3,$4::date,$5,'USD',$6) ON CONFLICT(reporting_account_id,ad_id,report_date) DO UPDATE SET last_import_id=EXCLUDED.last_import_id,amount_minor=EXCLUDED.amount_minor,observed_at=EXCLUDED.observed_at`, r.AccountID, r.ID, d.AdID, d.Date, d.AmountMinor, at)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE reporting_accounts SET source_revision=source_revision+1,meta_ad_account_id=COALESCE(meta_ad_account_id,NULLIF($3,'')),updated_at=$4 WHERE tenant_id=$1 AND id=$2`, r.TenantID, r.AccountID, metaAccountID, at)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE report_imports SET status='succeeded',completed_at=$3,applied_revision=$4,payload_ciphertext=NULL,payload_nonce=NULL,payload_key_version=NULL WHERE tenant_id=$1 AND id=$2`, r.TenantID, r.ID, at, revision+1)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
