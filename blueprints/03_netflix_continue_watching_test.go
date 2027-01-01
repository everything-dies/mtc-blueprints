package blueprints_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	coalesce "github.com/everything-dies/mtc-coalesce"
)

type playbackVal struct {
	positionSec int64
	updatedMS   int64
}

type playbackCoalescer struct {
	c *coalesce.Coalescer[playbackVal]
}

func (p *playbackCoalescer) SaveCheckpoint(ctx context.Context, tenant, profileID, mediaID string, positionSec, updatedMS int64) error {
	return p.c.Record(ctx, tenant, profileID+"#"+mediaID, playbackVal{positionSec: positionSec, updatedMS: updatedMS})
}

func TestPlayback03NetflixContinueWatchingPG17(t *testing.T) {
	pool := requirePG(t)

	c, err := coalesce.New(coalesce.Config[playbackVal]{
		MaxKeys:       10000,
		MaxBatchSize:  1000,
		FlushInterval: 100 * time.Millisecond,
		FlushTimeout:  5 * time.Second,
		Shards:        1,
		Merge: func(existing, incoming playbackVal) playbackVal {
			if incoming.updatedMS > existing.updatedMS {
				return incoming
			}
			return existing
		},
		Flush: func(ctx context.Context, tenant string, batch []coalesce.Entry[playbackVal]) error {
			tx, flushErr := pool.Begin(ctx)
			if flushErr != nil {
				return flushErr
			}
			defer func() { _ = tx.Rollback(ctx) }()

			_, flushErr = tx.Exec(ctx, `SELECT set_config('app.tenant', $1, true)`, tenant)
			if flushErr != nil {
				return flushErr
			}

			ids := make([]string, 0, len(batch))
			profileIDs := make([]string, 0, len(batch))
			mediaIDs := make([]string, 0, len(batch))
			positions := make([]int64, 0, len(batch))
			updateds := make([]int64, 0, len(batch))

			for _, e := range batch {
				parts := strings.Split(e.ID, "#")
				ids = append(ids, e.ID)
				profileIDs = append(profileIDs, parts[0])
				mediaIDs = append(mediaIDs, parts[1])
				positions = append(positions, e.Value.positionSec)
				updateds = append(updateds, e.Value.updatedMS)
			}

			_, flushErr = tx.Exec(ctx, `
				INSERT INTO public.playback_checkpoints (tenant, id, profile_id, media_id, position_sec, updated_ms)
				SELECT current_setting('app.tenant', true), id, profile_id, media_id, position_sec, updated_ms
				FROM UNNEST($1::text[], $2::text[], $3::text[], $4::bigint[], $5::bigint[]) AS t(id, profile_id, media_id, position_sec, updated_ms)
				ON CONFLICT (tenant, id) DO UPDATE SET
					position_sec = EXCLUDED.position_sec,
					updated_ms = EXCLUDED.updated_ms
				WHERE EXCLUDED.updated_ms >= public.playback_checkpoints.updated_ms
			`, ids, profileIDs, mediaIDs, positions, updateds)
			if flushErr != nil {
				return flushErr
			}
			return tx.Commit(ctx)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c.Start(ctx)

	svcs := app.Services{
		PlaybackCoalescer: app.NewPlaybackCoalescer(&playbackCoalescer{c: c}),
	}
	server := startService(t, pool, svcs, nil)

	// Send out-of-order requests for profile-1, ep-42
	// 1. newer timestamp first
	resp := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/acme/playback/ep-42/checkpoint", "acme-token", `{"profileId": "profile-1", "positionSec": 100, "updatedMs": 5000}`)
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		t.Fatalf("checkpoint 1 status %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// 2. older timestamp second (should be ignored by coalescer AND database)
	resp2 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/acme/playback/ep-42/checkpoint", "acme-token", `{"profileId": "profile-1", "positionSec": 50, "updatedMs": 2000}`)
	if resp2.StatusCode != http.StatusOK {
		_ = resp2.Body.Close()
		t.Fatalf("checkpoint 2 status %d", resp2.StatusCode)
	}
	_ = resp2.Body.Close()

	// 3. newest timestamp
	resp3 := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/acme/playback/ep-42/checkpoint", "acme-token", `{"profileId": "profile-1", "positionSec": 200, "updatedMs": 8000}`)
	if resp3.StatusCode != http.StatusOK {
		_ = resp3.Body.Close()
		t.Fatalf("checkpoint 3 status %d", resp3.StatusCode)
	}
	_ = resp3.Body.Close()

	// Drain via Close
	if closeErr := c.Close(t.Context()); closeErr != nil {
		t.Fatal(closeErr)
	}

	admin := storetest.Admin(t, pool)
	var pos int64
	err = admin.QueryRow(t.Context(), "SELECT position_sec FROM public.playback_checkpoints WHERE profile_id = 'profile-1' AND media_id = 'ep-42' AND tenant = 'acme'").Scan(&pos)
	if err != nil {
		t.Fatal(err)
	}
	if pos != 200 {
		t.Fatalf("expected position 200, got %d", pos)
	}

	// 0 globex leaks
	var globexCount int
	err = admin.QueryRow(t.Context(), "SELECT COUNT(*) FROM public.playback_checkpoints WHERE tenant = 'globex'").Scan(&globexCount)
	if err != nil {
		t.Fatal(err)
	}
	if globexCount != 0 {
		t.Fatalf("expected 0 globex leakage, got %d", globexCount)
	}
}
