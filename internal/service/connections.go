package service

import (
	"context"
	"errors"
	"time"

	"github.com/drldavis/mithril/internal/meta"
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
	Status          string          `json:"status"`
	AdAccount       *meta.AdAccount `json:"ad_account"`
	Dataset         *meta.Dataset   `json:"dataset"`
	LastReportedAt  *time.Time      `json:"last_reported_at"`
	ReportingStatus string          `json:"reporting_status"`
	ReportingReason *string         `json:"reporting_reason"`
}

type TrackingStatus struct {
	Status    string     `json:"status"`
	StartedAt *time.Time `json:"started_at"`
}

type ConnectionsService struct {
	squareStore *store.SquareStore
	metaStore   *store.MetaConnectionStore
	now         func() time.Time
}

func NewConnectionsService(squareStore *store.SquareStore, metaStore *store.MetaConnectionStore, now func() time.Time) *ConnectionsService {
	if now == nil {
		now = time.Now
	}
	return &ConnectionsService{squareStore: squareStore, metaStore: metaStore, now: now}
}

func (s *ConnectionsService) Get(ctx context.Context, tenant uuid.UUID) (Connections, error) {
	result := Connections{Square: SquareConnectionStatus{Status: "disconnected", SyncStatus: "not_started"}, Meta: MetaConnectionStatus{Status: "disconnected", ReportingStatus: "not_started"}, Tracking: TrackingStatus{Status: "inactive"}}
	connection, err := s.squareStore.Connection(ctx, tenant)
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
	rows, err := s.metaStore.ListMetadata(ctx, tenant)
	if err != nil {
		return Connections{}, ErrServiceUnavailable
	}
	for _, row := range rows {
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
	reporting, err := s.metaStore.ReportingState(ctx, tenant)
	if err != nil {
		return Connections{}, ErrServiceUnavailable
	}
	reportingStatus, reportingReason := reportingFreshness(reporting, s.now())
	result.Meta.ReportingStatus = reportingStatus
	if reportingReason != "" {
		result.Meta.ReportingReason = &reportingReason
	}
	if reporting.HasComplete() {
		result.Meta.LastReportedAt = reporting.LastCompleteAt
	}
	return result, nil
}
