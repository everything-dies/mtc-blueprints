package blueprints_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	coalesce "github.com/everything-dies/mtc-coalesce"
	"github.com/jackc/pgx/v5"
)

type locVal struct {
	lon, lat  float64
	updatedMS int64
}

type locationCoalescer struct {
	c *coalesce.Coalescer[locVal]
}

func (l *locationCoalescer) RecordLocation(ctx context.Context, tenant, driverID string, lon, lat float64, updatedMS int64) error {
	return l.c.Record(ctx, tenant, driverID, locVal{lon: lon, lat: lat, updatedMS: updatedMS})
}

func TestLocation06UberPostGISAndCoalescePG17(t *testing.T) {
	pool := requirePG(t)
	admin := storetest.Admin(t, pool)

	_, err := admin.Exec(t.Context(), `CREATE EXTENSION IF NOT EXISTS postgis`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = admin.Exec(t.Context(), `ALTER TABLE public.driver_locations ADD COLUMN IF NOT EXISTS geom geography(Point, 4326)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = admin.Exec(t.Context(), `CREATE INDEX IF NOT EXISTS driver_locations_geom_gix ON public.driver_locations USING gist (geom)`)
	if err != nil {
		t.Fatal(err)
	}

	c, err := coalesce.New(coalesce.Config[locVal]{
		MaxKeys:       10000,
		MaxBatchSize:  1000,
		FlushInterval: 100 * time.Millisecond,
		FlushTimeout:  5 * time.Second,
		Shards:        1,
		Merge:         coalesce.Latest[locVal],
		Flush: func(ctx context.Context, tenant string, batch []coalesce.Entry[locVal]) error {
			var tx pgx.Tx
			tx, err = pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback(ctx) }()

			_, err = tx.Exec(ctx, `SELECT set_config('app.tenant', $1, true)`, tenant)
			if err != nil {
				return err
			}

			var driverIDs []string
			var lons, lats []float64
			var updateds []int64

			for _, e := range batch {
				driverIDs = append(driverIDs, e.ID)
				lons = append(lons, e.Value.lon)
				lats = append(lats, e.Value.lat)
				updateds = append(updateds, e.Value.updatedMS)
			}

			_, err = tx.Exec(ctx, `
				INSERT INTO public.driver_locations (tenant, id, lon, lat, updated_ms, geom)
				SELECT current_setting('app.tenant', true), id, lon, lat, upd, ST_SetSRID(ST_MakePoint(lon, lat), 4326)::geography
				FROM UNNEST($1::text[], $2::double precision[], $3::double precision[], $4::bigint[]) AS t(id, lon, lat, upd)
				ON CONFLICT (tenant, id) DO UPDATE SET
					lon = EXCLUDED.lon,
					lat = EXCLUDED.lat,
					updated_ms = EXCLUDED.updated_ms,
					geom = ST_SetSRID(ST_MakePoint(EXCLUDED.lon, EXCLUDED.lat), 4326)::geography
			`, driverIDs, lons, lats, updateds)
			if err != nil {
				return err
			}
			return tx.Commit(ctx)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	c.Start(t.Context())

	svcs := app.Services{
		LocationCoalescer: app.NewLocationCoalescer(&locationCoalescer{c: c}),
	}
	server := startService(t, pool, svcs, nil)

	// acme drivers
	// Alexanderplatz (nearby)
	resp := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/acme/drivers/d-1/location", "acme-token", `{"lon": 13.4132, "lat": 52.5219}`)
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		t.Fatalf("driver d-1 status %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Potsdamer Platz (nearby)
	resp2 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/acme/drivers/d-2/location", "acme-token", `{"lon": 13.3777, "lat": 52.5096}`)
	if resp2.StatusCode != http.StatusOK {
		_ = resp2.Body.Close()
		t.Fatalf("driver d-2 status %d", resp2.StatusCode)
	}
	_ = resp2.Body.Close()

	// Munich (distant)
	resp3 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/acme/drivers/d-3/location", "acme-token", `{"lon": 11.5820, "lat": 48.1351}`)
	if resp3.StatusCode != http.StatusOK {
		_ = resp3.Body.Close()
		t.Fatalf("driver d-3 status %d", resp3.StatusCode)
	}
	_ = resp3.Body.Close()

	// globex driver (Alexanderplatz)
	resp4 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/globex/drivers/d-4/location", "globex-token", `{"lon": 13.4132, "lat": 52.5219}`)
	if resp4.StatusCode != http.StatusOK {
		_ = resp4.Body.Close()
		t.Fatalf("driver d-4 status %d", resp4.StatusCode)
	}
	_ = resp4.Body.Close()

	if closeErr := c.Close(t.Context()); closeErr != nil {
		t.Fatal(closeErr)
	}

	// Query
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()

	_, err = tx.Exec(t.Context(), `SELECT set_config('app.tenant', 'acme', true)`)
	if err != nil {
		t.Fatal(err)
	}

	rows, err := tx.Query(t.Context(), `
		SELECT id FROM public.driver_locations
		WHERE ST_DWithin(geom, ST_SetSRID(ST_MakePoint(13.4132, 52.5219), 4326)::geography, 5000)
	`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var drivers []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		drivers = append(drivers, id)
	}

	if len(drivers) != 2 {
		t.Fatalf("expected 2 nearby drivers, got %d: %v", len(drivers), drivers)
	}
	hasD1, hasD2 := false, false
	for _, d := range drivers {
		if d == "d-1" {
			hasD1 = true
		}
		if d == "d-2" {
			hasD2 = true
		}
	}
	if !hasD1 || !hasD2 {
		t.Fatalf("expected d-1 and d-2, got %v", drivers)
	}
}
