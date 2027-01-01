package blueprints_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/everything-dies/mtc-blueprints/app"
	coalesce "github.com/everything-dies/mtc-coalesce"
)

type likeCoalescer struct {
	c *coalesce.Coalescer[int64]
}

func (l *likeCoalescer) RecordLike(ctx context.Context, tenant, postID string, delta int64) error {
	return l.c.Record(ctx, tenant, postID, delta)
}

func TestLikes01InstagramShardedPG17(t *testing.T) {
	pool := requirePG(t)

	c, err := coalesce.New(coalesce.Config[int64]{
		MaxKeys:       10000,
		MaxBatchSize:  1000,
		FlushInterval: 100 * time.Millisecond,
		FlushTimeout:  5 * time.Second,
		Shards:        16,
		Merge:         coalesce.AddInt64,
		Flush: func(ctx context.Context, tenant string, batch []coalesce.Entry[int64]) error {
			tx, flushErr := pool.Begin(ctx)
			if flushErr != nil {
				return flushErr
			}
			defer func() { _ = tx.Rollback(ctx) }()

			_, flushErr = tx.Exec(ctx, `SELECT set_config('app.tenant', $1, true)`, tenant)
			if flushErr != nil {
				return flushErr
			}

			var ids []string
			var postIDs []string
			var buckets []int32
			var counts []int64

			for _, e := range batch {
				ids = append(ids, fmt.Sprintf("%s#%d", e.ID, e.Bucket))
				postIDs = append(postIDs, e.ID)
				buckets = append(buckets, int32(e.Bucket&0x7F))
				counts = append(counts, e.Value)
			}

			_, flushErr = tx.Exec(ctx, `
				INSERT INTO public.post_like_buckets (tenant, id, post_id, bucket, delta)
				SELECT current_setting('app.tenant', true), id, post_id, bucket, delta
				FROM UNNEST($1::text[], $2::text[], $3::integer[], $4::bigint[]) AS t(id, post_id, bucket, delta)
				ON CONFLICT (tenant, id) DO UPDATE SET delta = public.post_like_buckets.delta + EXCLUDED.delta
			`, ids, postIDs, buckets, counts)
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
		LikeCoalescer: app.NewLikeCoalescer(&likeCoalescer{c: c}),
	}
	server := startService(t, pool, svcs, nil)

	var wg sync.WaitGroup
	for i := 0; i < 1000; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			resp := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/acme/posts/viral-post-1/likes", "acme-token", `{"delta": 1}`)
			if resp.StatusCode != http.StatusOK {
				t.Errorf("acme record-like status %d", resp.StatusCode)
			}
			_ = resp.Body.Close()
		}()
		go func() {
			defer wg.Done()
			resp := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/tenants/globex/posts/viral-post-1/likes", "globex-token", `{"delta": 1}`)
			if resp.StatusCode != http.StatusOK {
				t.Errorf("globex record-like status %d", resp.StatusCode)
			}
			_ = resp.Body.Close()
		}()
	}
	wg.Wait()

	if closeErr := c.Close(t.Context()); closeErr != nil {
		t.Fatal(closeErr)
	}

	checkLikes := func(token string) {
		resp := doJSON(t, server.Client(), http.MethodGet, server.URL+"/api/v1/posts/viral-post-1/likes", token, "")
		defer func() { _ = resp.Body.Close() }()
		var out struct {
			Likes int64 `json:"likes"`
		}
		if decErr := json.NewDecoder(resp.Body).Decode(&out); decErr != nil {
			t.Fatal(decErr)
		}
		if out.Likes != 1000 {
			t.Fatalf("expected 1000 likes, got %d", out.Likes)
		}
	}

	checkLikes("acme-token")
	checkLikes("globex-token")
}
