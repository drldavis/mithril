package service

import (
	"context"
	"time"

	"github.com/drldavis/mithril/internal/meta"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

type Connections struct {
	Square   SquareConnection `json:"square"`
	Meta     MetaConnection   `json:"meta"`
	Tracking TrackingState    `json:"tracking"`
}

type SquareConnection struct {
	Status       string     `json:"status"`
	MerchantName *string    `json:"merchant_name"`
	LastSyncedAt *time.Time `json:"last_synced_at"`
	SyncStatus   string     `json:"sync_status"`
}

type MetaConnection struct {
	Status          string          `json:"status"`
	AdAccount       *meta.AdAccount `json:"ad_account"`
	Dataset         *meta.Dataset   `json:"dataset"`
	LastReportedAt  *time.Time      `json:"last_reported_at"`
	ReportingStatus string          `json:"reporting_status"`
}

type TrackingState struct {
	Status    string     `json:"status"`
	StartedAt *time.Time `json:"started_at"`
}

type ConnectionService struct {
	store *store.MetaConnectionStore
	now   func() time.Time
}

func NewConnectionService(connectionStore *store.MetaConnectionStore, now func() time.Time) *ConnectionService {
	if now == nil {
		now = time.Now
	}
	return &ConnectionService{store: connectionStore, now: now}
}

func (s *ConnectionService) Get(ctx context.Context, tenant uuid.UUID) (Connections, error) {
	result := Connections{
		Square:   SquareConnection{Status: "disconnected", SyncStatus: "not_started"},
		Meta:     MetaConnection{Status: "disconnected", ReportingStatus: "not_started"},
		Tracking: TrackingState{Status: "inactive"},
	}
	rows, err := s.store.ListMetadata(ctx, tenant)
	if err != nil {
		return Connections{}, ErrServiceUnavailable
	}
	for _, row := range rows {
		if row.Provider == "square" {
			result.Square.Status = row.Status
			continue
		}
		if row.Provider != "meta" {
			continue
		}
		result.Meta.Status = row.Status
		if row.Status == "disconnected" {
			continue
		}
		if row.Status == "needs_reauthorization" || expired(row.ExpiresAt, s.now()) {
			result.Meta.Status = "needs_reauthorization"
		} else if row.Selection == nil {
			result.Meta.Status = "selection_required"
		} else if row.MetaTokenType == "USER" {
			result.Meta.Status = "delivery_authorization_required"
		}
		if selected := row.Selection; selected != nil {
			result.Meta.AdAccount = &meta.AdAccount{ID: selected.AdAccountID, Name: selected.AdAccountName, Currency: selected.Currency, Timezone: selected.Timezone}
			result.Meta.Dataset = &meta.Dataset{ID: selected.DatasetID, Name: selected.DatasetName}
		}
	}
	return result, nil
}
