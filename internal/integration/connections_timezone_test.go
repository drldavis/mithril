package integration_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestConnectionsTimestampsRemainUTCOnNonUTCServer(t *testing.T) {
	f := newReportingFixture(t)
	ctx := context.Background()
	if err := f.square.service.SyncTenant(ctx, f.square.tenant); err != nil {
		t.Fatal(err)
	}
	if err := f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
		t.Fatal(err)
	}
	config := f.square.pool.Config()
	config.AfterConnect = func(_ context.Context, connection *pgx.Conn) error {
		connection.TypeMap().RegisterType(&pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID, Codec: &pgtype.TimestamptzCodec{ScanLocation: time.FixedZone("Mountain", -6*60*60)}})
		return nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	connections := service.NewConnectionsService(store.NewSquareStore(pool), store.NewMetaConnectionStore(pool), f.square.clock.Now)
	result, err := connections.Get(ctx, f.square.tenant)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Square struct {
			LastSyncedAt string `json:"last_synced_at"`
		} `json:"square"`
		Meta struct {
			LastReportedAt string `json:"last_reported_at"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(encoded, &body); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"last_synced_at": body.Square.LastSyncedAt, "last_reported_at": body.Meta.LastReportedAt} {
		instant, err := time.Parse(time.RFC3339Nano, value)
		if err != nil || value != instant.UTC().Format(time.RFC3339Nano) || !instant.Equal(f.square.clock.Now()) {
			t.Errorf("%s must preserve its instant in UTC: %q", name, value)
		}
	}
}
