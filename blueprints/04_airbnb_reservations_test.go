package blueprints_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mechanization-takes-command/platform/fake"
	"github.com/everything-dies/mechanization-takes-command/platform/postgres"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/service"
	mtcguard "github.com/everything-dies/mtc-guard"
)

func TestReservations04AirbnbOverlapAndGuardPG17(t *testing.T) {
	pool := requirePG(t)

	_, err := pool.Exec(t.Context(), `CREATE EXTENSION IF NOT EXISTS btree_gist`)
	if err != nil {
		t.Fatal(err)
	}

	_, err = pool.Exec(t.Context(), `
		ALTER TABLE public.reservations 
		ADD CONSTRAINT reservations_no_overlap 
		EXCLUDE USING gist (tenant WITH =, listing_id WITH =, daterange(check_in, check_out, '[)') WITH &&) 
		WHERE (status IN ('held', 'confirmed'))
	`)
	if err != nil {
		t.Logf("Constraint might already exist: %v", err)
	}

	db := postgres.New(pool, postgres.WithMigrations(migrations))
	deps := platform.Dependencies{
		Store:  db,
		Clock:  fake.NewClock(),
		Logger: &fake.Logger{},
		Tokens: fake.Tokens{
			"acme-token":   {UserID: "alice", Tenant: "acme", Grants: map[string][]string{"acme": {"read", "write"}}},
			"globex-token": {UserID: "bob", Tenant: "globex", Grants: map[string][]string{"globex": {"read", "write"}}},
		},
	}
	svc, err := service.NewServiceWithServices(deps, app.Services{})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = svc.Stop(context.WithoutCancel(t.Context()))
	})

	guard := mtcguard.New(mtcguard.Config{
		PoolSaturation: func() float64 {
			stat := pool.Stat()
			if stat.MaxConns() == 0 {
				return 0
			}
			return float64(stat.AcquiredConns()) / float64(stat.MaxConns())
		},
		TenantFunc: mtcguard.TokenTenantFunc(deps.Tokens),
	})

	server := httptest.NewServer(guard.Wrap(svc.HTTP))
	t.Cleanup(server.Close)

	var wg sync.WaitGroup
	var successCount atomic.Int32
	var failCount atomic.Int32
	var holdID string
	var holdMutex sync.Mutex

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/listings/villa-1/reservations", "acme-token", `{"checkIn": "2027-07-01", "checkOut": "2027-07-05"}`)
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode == http.StatusCreated {
				successCount.Add(1)
				var out struct {
					ReservationID string `json:"reservationId"`
				}
				_ = json.NewDecoder(resp.Body).Decode(&out)
				holdMutex.Lock()
				holdID = out.ReservationID
				holdMutex.Unlock()
			} else {
				failCount.Add(1)
			}
		}()
	}
	wg.Wait()

	if s := successCount.Load(); s != 1 {
		t.Fatalf("expected 1 success, got %d", s)
	}
	if f := failCount.Load(); f != 9 {
		t.Fatalf("expected 9 failures, got %d", f)
	}

	// Confirm with wrong version
	resp := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/reservations/"+holdID+"/confirm", "acme-token", `{"expectedVersion": 999}`)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 conflict, got %d", resp.StatusCode)
	}

	// Confirm with correct version
	resp2 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/reservations/"+holdID+"/confirm", "acme-token", `{"expectedVersion": 1}`)
	defer func() { _ = resp2.Body.Close() }()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp2.StatusCode)
	}

	// globex should be able to book same dates
	resp3 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/listings/villa-1/reservations", "globex-token", `{"checkIn": "2027-07-01", "checkOut": "2027-07-05"}`)
	defer func() { _ = resp3.Body.Close() }()
	if resp3.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created for globex, got %d", resp3.StatusCode)
	}
}
