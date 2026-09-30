package service

import (
	"context"
	"errors"
	"time"

	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

type Connections struct {
	Square   SquareConnectionStatus `json:"square"`
	Meta     MetaConnectionStatus   `json:"meta"`
	Tracking TrackingStatus         `json:"tracking"`
}

type SquareConnectionStatus struct {
	Status       string     `json:"status"`
	MerchantName *string    `json:"merchant_name"`
	LastSyncedAt *time.Time `json:"last_synced_at"`
	SyncStatus   string     `json:"sync_status"`
}

type MetaConnectionStatus struct {
	Status          string     `json:"status"`
	AdAccount       any        `json:"ad_account"`
	Dataset         any        `json:"dataset"`
	LastReportedAt  *time.Time `json:"last_reported_at"`
	ReportingStatus string     `json:"reporting_status"`
}

type TrackingStatus struct {
	Status    string     `json:"status"`
	StartedAt *time.Time `json:"started_at"`
}

type ConnectionsService struct {
	store *store.SquareStore
	now   func() time.Time
}

func NewConnectionsService(storage *store.SquareStore, now func() time.Time) *ConnectionsService {
	if now == nil {
		now = time.Now
	}
	return &ConnectionsService{store: storage, now: now}
}

func (s *ConnectionsService) Get(ctx context.Context, tenant uuid.UUID) (Connections, error) {
	result := Connections{Square: SquareConnectionStatus{Status: "disconnected", SyncStatus: "not_started"}, Meta: MetaConnectionStatus{Status: "disconnected", ReportingStatus: "not_started"}, Tracking: TrackingStatus{Status: "inactive"}}
	connection, err := s.store.Connection(ctx, tenant)
	if err != nil && !errors.Is(err, store.ErrSquareNotFound) {
		return result, err
	}
	if err == nil {
		result.Square.Status = connection.Status
		result.Square.MerchantName = connection.MerchantName
		result.Square.LastSyncedAt = connection.LastSyncedAt
		switch {
		case connection.SyncFailed:
			result.Square.SyncStatus = "failed"
		case connection.LastSyncedAt != nil:
			result.Square.SyncStatus = "current"
			if s.now().Sub(*connection.LastSyncedAt) > 2*time.Hour {
				result.Square.SyncStatus = "stale"
			}
		}
		if connection.TrackingStartedAt != nil {
			result.Tracking = TrackingStatus{Status: "active", StartedAt: connection.TrackingStartedAt}
		}
	}
	result.Meta.Status, err = s.store.ProviderStatus(ctx, tenant, "meta")
	return result, err
}
