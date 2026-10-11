package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

func TestReportUploadsRetryAfterExpiryAndRestart(t *testing.T) {
	f := newUploadFixture(t)
	files := leadCSV("123,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n")
	p := f.preview(t, "leads", files)
	key := uuid.NewString()
	a := f.accept(t, p, files, key)
	f.square.clock.Advance(2 * time.Hour)
	storage := store.NewReportingStore(f.square.pool)
	f.imports = service.NewReportImportService(storage, credentials.NewVault(f.square.keyring), f.square.clock.Now)
	again, err := f.imports.Accept(context.Background(), f.square.tenant, uuid.MustParse(key), *p.Token, files)
	if err != nil || again != a {
		t.Fatalf("accepted retry changed: %+v %v", again, err)
	}
	changed := leadCSV("999,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n")
	if _, err = f.imports.Accept(context.Background(), f.square.tenant, uuid.MustParse(key), *p.Token, changed); !errors.Is(err, store.ErrImportConflict) {
		t.Fatal("changed retry", err)
	}
	if _, err = f.imports.Accept(context.Background(), f.square.tenant, uuid.New(), *p.Token, files); !errors.Is(err, service.ErrPreviewExpired) {
		t.Fatal("new expired request", err)
	}
	var wg sync.WaitGroup
	failures := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); failures <- f.imports.ProcessPending(context.Background()) }()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	status, err := f.imports.Get(context.Background(), f.square.tenant, a.ID)
	if err != nil || status.Status != "succeeded" {
		t.Fatal(status.Status, err)
	}
	next := f.preview(t, "leads", files)
	if next.Summary.Unchanged == nil || *next.Summary.Unchanged != 1 {
		t.Fatalf("duplicate imported twice: %+v", next.Summary)
	}
}
func TestReportUploadsQueuedRevisionConflict(t *testing.T) {
	f := newUploadFixture(t)
	files := leadCSV("123,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n")
	p := f.preview(t, "leads", files)
	first := f.accept(t, p, files, uuid.NewString())
	f.square.clock.Advance(time.Second)
	second := f.accept(t, p, files, uuid.NewString())
	if err := f.imports.ProcessPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	a, err := f.imports.Get(context.Background(), f.square.tenant, first.ID)
	if err != nil || a.Status != "succeeded" {
		t.Fatal(a.Status, err)
	}
	b, err := f.imports.Get(context.Background(), f.square.tenant, second.ID)
	if err != nil || b.Status != "failed" || b.Failure == nil || b.Failure.Code != "source_changed" {
		t.Fatalf("stale review published: %+v %v", b, err)
	}
	fresh := f.preview(t, "leads", files)
	if *fresh.Summary.Unchanged != 1 {
		t.Fatal("failed batch altered facts")
	}
}
func TestReportUploadsParallelFirstAcceptance(t *testing.T) {
	f := newUploadFixture(t)
	files := leadCSV("123,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n")
	p := f.preview(t, "leads", files)
	key := uuid.New()
	results := make(chan service.ImportAcceptance, 2)
	failures := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := f.imports.Accept(context.Background(), f.square.tenant, key, *p.Token, files)
			results <- r
			failures <- err
		}()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	a, b := <-results, <-results
	if a != b {
		t.Fatal("parallel retry got different IDs")
	}
	if err := f.imports.ProcessPending(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestReportUploadsRecoverProcessingAfterWorkerLoss(t *testing.T) {
	f := newUploadFixture(t)
	files := leadCSV("123,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n")
	a := f.accept(t, f.preview(t, "leads", files), files, uuid.NewString())
	ctx := context.Background()
	// Exercise the worker's durable claim API, then discard the worker before publication.
	storage := store.NewReportingStore(f.square.pool)
	if err := storage.WithReportingLock(ctx, f.square.tenant, "report-import", func(locked *store.ReportingStore) error { return locked.StartImport(ctx, f.square.tenant, a.ID) }); err != nil {
		t.Fatal(err)
	}
	f.imports = service.NewReportImportService(store.NewReportingStore(f.square.pool), credentials.NewVault(f.square.keyring), f.square.clock.Now)
	if err := f.imports.ProcessPending(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := f.imports.Get(ctx, f.square.tenant, a.ID)
	if err != nil || r.Status != "succeeded" {
		t.Fatal("processing import not recovered", r.Status, err)
	}
	if err = f.imports.ProcessPending(ctx); err != nil {
		t.Fatal(err)
	}
	p := f.preview(t, "leads", files)
	if *p.Summary.Unchanged != 1 {
		t.Fatal("recovered facts duplicated")
	}
}

func TestReportUploadsFailureHTTPContract(t *testing.T) {
	f := newUploadFixture(t)
	files := leadCSV("123,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n")
	p := f.preview(t, "leads", files)
	f.accept(t, p, files, uuid.NewString())
	f.square.clock.Advance(time.Second)
	conflict := f.accept(t, p, files, uuid.NewString())
	if err := f.imports.ProcessPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	check := func(id uuid.UUID, code string) {
		t.Helper()
		response := f.square.request("GET", "/api/v1/reporting/imports/"+id.String(), "", f.square.token)
		var body service.ReportImportStatus
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != 200 || body.Status != "failed" || body.Failure == nil || body.Failure.Code != code || body.Failure.Message == "" {
			t.Fatalf("failure response %d %s", response.Code, response.Body)
		}
		checkSafe(t, response.Body.String())
	}
	check(conflict.ID, "source_changed")
	pending := f.accept(t, f.preview(t, "leads", files), files, uuid.NewString())
	otherKey, err := credentials.ParseKeyring("other", `{"other":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}`)
	if err != nil {
		t.Fatal(err)
	}
	worker := service.NewReportImportService(store.NewReportingStore(f.square.pool), credentials.NewVault(otherKey), f.square.clock.Now)
	if err = worker.ProcessPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	check(pending.ID, "import_failed")
}
