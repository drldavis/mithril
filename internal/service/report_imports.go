package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

var ErrPreviewChanged = errors.New("report preview changed")
var ErrPreviewExpired = errors.New("report preview expired")

type ReportImportService struct {
	store *store.ReportingStore
	vault *credentials.Vault
	now   func() time.Time
}

func NewReportImportService(storage *store.ReportingStore, vault *credentials.Vault, now func() time.Time) *ReportImportService {
	if now == nil {
		now = time.Now
	}
	return &ReportImportService{storage, vault, now}
}

type reportPreviewToken struct {
	Version                       int
	AccountID                     uuid.UUID
	Revision                      int64
	Kind, Timezone, MetaAccountID string
	Metadata                      ReportUploadMetadata
	Digests                       []string
	Summary                       store.ImportSummary
	ExpiresAt                     time.Time
}
type ImportAcceptance struct {
	ID          uuid.UUID `json:"id"`
	Kind        string    `json:"kind"`
	Status      string    `json:"status"`
	SubmittedAt time.Time `json:"submitted_at"`
}

func acceptedImport(r store.ReportImportRecord) ImportAcceptance {
	return ImportAcceptance{r.ID, r.Kind, "queued", r.SubmittedAt}
}
func uploadLeadPurpose(account uuid.UUID, id string) string {
	return "reporting-upload-lead:" + account.String() + ":" + id + ":v1"
}
func (s *ReportImportService) Preview(ctx context.Context, tenant uuid.UUID, kind string, files []ReportUploadFile, metadata ReportUploadMetadata) (ReportPreview, error) {
	saved, err := s.store.UploadedPreviewSnapshot(ctx, tenant, kind)
	if err != nil {
		return ReportPreview{}, ErrServiceUnavailable
	}
	preview, payload, err := (MetaExportParser{}).Parse(kind, files, metadata, saved.Account.Timezone, saved.Account.MetaAccountID)
	if err != nil {
		return preview, err
	}
	if !preview.Ready {
		return preview, nil
	}
	oldLeads := map[string]importedLead{}
	for _, l := range saved.Leads {
		var contact reportingContact
		if err = s.vault.Open(tenant, uploadLeadPurpose(saved.Account.ID, l.ID), l.Contact, &contact); err != nil {
			return preview, ErrServiceUnavailable
		}
		oldLeads[l.ID] = importedLead{l.ID, l.AdID, l.FormID, l.Source, l.SubmittedAt.UTC(), contact}
	}
	oldSpend := map[string]store.ReportingSpend{}
	for _, d := range saved.Spend {
		d.ObservedAt = time.Time{}
		oldSpend[d.AdID+":"+d.Date] = d
	}
	added, updated, unchanged, excluded := 0, 0, 0, 0
	for _, l := range payload.Leads {
		if l.Source != "paid_form" {
			excluded++
			reason := l.Source
			if reason == "unknown" {
				reason = "unknown_source"
			}
			preview.Summary.ExcludedByReason[reason]++
			continue
		}
		old, ok := oldLeads[l.ID]
		if !ok {
			added++
		} else if reflect.DeepEqual(old, l) {
			unchanged++
		} else {
			updated++
		}
	}
	for _, d := range payload.Spend {
		old, ok := oldSpend[d.AdID+":"+d.Date]
		if !ok {
			added++
		} else if old == d {
			unchanged++
		} else {
			updated++
		}
	}
	preview.Summary.New = &added
	preview.Summary.Updated = &updated
	preview.Summary.Unchanged = &unchanged
	preview.Summary.Excluded = &excluded
	token := reportPreviewToken{Version: ReportParserVersion, AccountID: saved.Account.ID, Revision: saved.Account.Revision, Kind: kind, Timezone: *preview.Timezone, MetaAccountID: payload.MetaAccountID, Metadata: metadata, Summary: preview.Summary, ExpiresAt: s.now().UTC().Add(time.Hour)}
	for _, f := range preview.Files {
		token.Digests = append(token.Digests, f.Digest)
	}
	sealed, err := s.vault.Seal(tenant, "report-preview:v1", token)
	if err != nil {
		return preview, ErrServiceUnavailable
	}
	encoded, err := json.Marshal(sealed)
	if err != nil {
		return preview, ErrServiceUnavailable
	}
	text := base64.RawURLEncoding.EncodeToString(encoded)
	preview.Token = &text
	preview.ExpiresAt = &token.ExpiresAt
	return preview, nil
}
func importRequestDigest(token string, files []ReportUploadFile) []byte {
	hash := sha256.New()
	var length [8]byte
	for _, data := range append([][]byte{[]byte(token)}, uploadFileBytes(files)...) {
		binary.BigEndian.PutUint64(length[:], uint64(len(data)))
		hash.Write(length[:])
		hash.Write(data)
	}
	return hash.Sum(nil)
}
func uploadFileBytes(files []ReportUploadFile) [][]byte {
	result := make([][]byte, 0, len(files))
	for _, f := range files {
		result = append(result, f.Data)
	}
	return result
}
func (s *ReportImportService) Accept(ctx context.Context, tenant, key uuid.UUID, tokenText string, files []ReportUploadFile) (ImportAcceptance, error) {
	if key == uuid.Nil || len(tokenText) > 65536 || len(files) < 1 || len(files) > 10 {
		return ImportAcceptance{}, ErrReportInput
	}
	total := 0
	for _, f := range files {
		total += len(f.Data)
	}
	if total > ReportUploadMaxBytes {
		return ImportAcceptance{}, ErrReportSize
	}
	digest := importRequestDigest(tokenText, files)
	existing, err := s.store.ImportByKey(ctx, tenant, key)
	if err == nil {
		if !reflect.DeepEqual(existing.Digest, digest) {
			return ImportAcceptance{}, store.ErrImportConflict
		}
		return acceptedImport(existing), nil
	}
	if !errors.Is(err, store.ErrImportNotFound) {
		return ImportAcceptance{}, ErrServiceUnavailable
	}
	data, err := base64.RawURLEncoding.DecodeString(tokenText)
	if err != nil {
		return ImportAcceptance{}, ErrPreviewChanged
	}
	var sealed credentials.Sealed
	if json.Unmarshal(data, &sealed) != nil {
		return ImportAcceptance{}, ErrPreviewChanged
	}
	var token reportPreviewToken
	if err = s.vault.Open(tenant, "report-preview:v1", sealed, &token); err != nil {
		return ImportAcceptance{}, ErrPreviewChanged
	}
	if !s.now().Before(token.ExpiresAt) {
		return ImportAcceptance{}, ErrPreviewExpired
	}
	if token.Version != ReportParserVersion {
		return ImportAcceptance{}, ErrPreviewChanged
	}
	preview, payload, err := (MetaExportParser{}).Parse(token.Kind, files, token.Metadata, token.Timezone, token.MetaAccountID)
	if err != nil {
		return ImportAcceptance{}, err
	}
	if !preview.Ready || len(preview.Files) != len(token.Digests) {
		return ImportAcceptance{}, ErrPreviewChanged
	}
	for i, f := range preview.Files {
		if f.Digest != token.Digests[i] {
			return ImportAcceptance{}, ErrPreviewChanged
		}
	}
	id := uuid.New()
	account := token.AccountID
	if account == uuid.Nil {
		account = uuid.New()
	}
	pending, err := s.vault.Seal(tenant, "report-import:"+id.String()+":v1", payload)
	if err != nil {
		return ImportAcceptance{}, ErrServiceUnavailable
	}
	record := store.ReportImportRecord{ID: id, AccountID: account, TenantID: tenant, IdempotencyKey: key, Digest: digest, PreviewRevision: token.Revision, ParserVersion: ReportParserVersion, Kind: token.Kind, Status: "queued", SubmittedAt: s.now().UTC().Truncate(time.Microsecond), Summary: token.Summary, Payload: pending}
	for _, f := range preview.Files {
		record.Files = append(record.Files, f)
		record.Evidence = append(record.Evidence, store.ImportFileEvidence{ImportFile: f, ByteDigest: f.Digest, MetaAccountID: f.AccountID, SourceIdentity: f.SourceIDs})
	}
	record, err = s.store.AcceptImport(ctx, record, token.Timezone, payload.MetaAccountID)
	if errors.Is(err, store.ErrReportingScopeChanged) {
		return ImportAcceptance{}, ErrPreviewChanged
	}
	if err != nil {
		if errors.Is(err, store.ErrImportConflict) {
			return ImportAcceptance{}, err
		}
		return ImportAcceptance{}, ErrServiceUnavailable
	}
	return acceptedImport(record), nil
}

type ReportImportFailure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type ReportImportStatus struct {
	ID          uuid.UUID            `json:"id"`
	Kind        string               `json:"kind"`
	Status      string               `json:"status"`
	SubmittedAt time.Time            `json:"submitted_at"`
	CompletedAt *time.Time           `json:"completed_at"`
	Files       []store.ImportFile   `json:"files"`
	Summary     store.ImportSummary  `json:"summary"`
	Failure     *ReportImportFailure `json:"failure"`
}

func (s *ReportImportService) Get(ctx context.Context, tenant, id uuid.UUID) (ReportImportStatus, error) {
	record, err := s.store.Import(ctx, tenant, id)
	if err != nil {
		if !errors.Is(err, store.ErrImportNotFound) {
			err = ErrServiceUnavailable
		}
		return ReportImportStatus{}, err
	}
	result := ReportImportStatus{ID: record.ID, Kind: record.Kind, Status: record.Status, SubmittedAt: record.SubmittedAt, CompletedAt: record.CompletedAt, Files: record.Files, Summary: record.Summary}
	if record.Failure != nil {
		message := "The import could not be completed. Review and upload the files again."
		if *record.Failure == "source_changed" {
			message = "Reporting data changed after this review. Create a new preview before importing."
		}
		result.Failure = &ReportImportFailure{Code: *record.Failure, Message: message}
	}
	return result, nil
}

func (s *ReportImportService) ProcessPending(ctx context.Context) error {
	tenants, err := s.store.PendingImportTenants(ctx)
	if err != nil {
		return ErrServiceUnavailable
	}
	var failures []error
	for _, tenant := range tenants {
		if err = s.ProcessTenant(ctx, tenant); err != nil && !errors.Is(err, store.ErrReportingBusy) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
func (s *ReportImportService) ProcessTenant(ctx context.Context, tenant uuid.UUID) error {
	err := s.store.WithReportingLock(ctx, tenant, "report-import", func(storage *store.ReportingStore) error {
		for {
			r, err := storage.NextImport(ctx, tenant)
			if errors.Is(err, store.ErrImportNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			if err = storage.StartImport(ctx, tenant, r.ID); err != nil {
				return err
			}
			var payload normalizedReportUpload
			if r.ParserVersion != ReportParserVersion || s.vault.Open(tenant, "report-import:"+r.ID.String()+":v1", r.Payload, &payload) != nil {
				if err = storage.FailImport(ctx, tenant, r.ID, s.now().UTC(), "import_failed"); err != nil {
					return err
				}
				continue
			}
			leads := make([]store.ReportingLead, 0, len(payload.Leads))
			for _, l := range payload.Leads {
				sealed, err := s.vault.Seal(tenant, uploadLeadPurpose(r.AccountID, l.ID), l.Contact)
				if err != nil {
					return err
				}
				leads = append(leads, store.ReportingLead{ID: l.ID, AdID: l.AdID, FormID: l.FormID, Source: l.Source, SubmittedAt: l.SubmittedAt, Contact: sealed})
			}
			err = storage.CommitImport(ctx, r, leads, payload.Spend, payload.MetaAccountID, s.now().UTC())
			if errors.Is(err, store.ErrReportingScopeChanged) {
				if err = storage.FailImport(ctx, tenant, r.ID, s.now().UTC(), "source_changed"); err != nil {
					return err
				}
				continue
			}
			if err != nil {
				// An interrupted commit may have succeeded. Keep uncertain work recoverable;
				// next startup rereads its durable status before applying any facts.
				current, readErr := storage.Import(ctx, tenant, r.ID)
				if readErr == nil && current.Status == "succeeded" {
					continue
				}
				return err
			}
		}
	})
	if err != nil && !errors.Is(err, store.ErrReportingBusy) {
		return ErrServiceUnavailable
	}
	return err
}
