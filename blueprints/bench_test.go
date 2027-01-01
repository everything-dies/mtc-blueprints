package blueprints_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mechanization-takes-command/platform/fake"
	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	recordlike "github.com/everything-dies/mtc-blueprints/features/record-like"
	"github.com/everything-dies/mtc-blueprints/internal/circle3"
	"github.com/everything-dies/mtc-blueprints/service"
	coalesce "github.com/everything-dies/mtc-coalesce"
	mtcgrpc "github.com/everything-dies/mtc-grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

func reportLatencyMetrics(b *testing.B, samples []int64, elapsed time.Duration, totalOps int) {
	b.Helper()
	if len(samples) == 0 || totalOps == 0 || elapsed <= 0 {
		return
	}
	slices.Sort(samples)
	p50 := samples[len(samples)/2]
	p99Idx := (len(samples) * 99) / 100
	if p99Idx >= len(samples) {
		p99Idx = len(samples) - 1
	}
	p99 := samples[p99Idx]
	b.ReportMetric(float64(p50)/1000.0, "p50_us")
	b.ReportMetric(float64(p99)/1000.0, "p99_us")
	b.ReportMetric(float64(totalOps)/elapsed.Seconds(), "req/s")
}

// ── Benchmark 01: Hot-Key Contention on Live PG 17 (Naive Row Lock vs. mtc-coalesce Shards:16) ──

func Benchmark01HotKeyContentionPG17(b *testing.B) {
	if os.Getenv("STORETEST_DATABASE_URL") == "" {
		b.Skip("STORETEST_DATABASE_URL unset")
	}

	b.Run("NaiveRowLock_C32", func(b *testing.B) {
		pool := storetest.New(b, "INSERT INTO public.tenants (id, name, region) VALUES ('acme', 'Acme Corp', 'eu')")
		const concurrency = 32
		var pgTxns atomic.Int64
		var mu sync.Mutex
		samples := make([]int64, 0, b.N)

		b.ResetTimer()
		start := time.Now()
		var idx atomic.Int64
		var wg sync.WaitGroup
		for range concurrency {
			wg.Add(1)
			go func() {
				defer wg.Done()
				local := make([]int64, 0, 64)
				for {
					n := idx.Add(1)
					if n > int64(b.N) {
						break
					}
					t0 := time.Now()
					tx, err := pool.Begin(b.Context())
					if err != nil {
						b.Error(err)
						return
					}
					if _, err = tx.Exec(b.Context(), `SELECT set_config('app.tenant', 'acme', true)`); err != nil {
						_ = tx.Rollback(b.Context())
						b.Error(err)
						return
					}
					_, err = tx.Exec(b.Context(), `
						INSERT INTO public.post_like_buckets (tenant, id, post_id, bucket, delta)
						VALUES (current_setting('app.tenant', true), 'viral-bench#0', 'viral-bench', 0, 1)
						ON CONFLICT (tenant, id) DO UPDATE SET delta = public.post_like_buckets.delta + 1
					`)
					if err != nil {
						_ = tx.Rollback(b.Context())
						b.Error(err)
						return
					}
					if err = tx.Commit(b.Context()); err != nil {
						b.Error(err)
						return
					}
					pgTxns.Add(1)
					local = append(local, time.Since(t0).Nanoseconds())
				}
				mu.Lock()
				samples = append(samples, local...)
				mu.Unlock()
			}()
		}
		wg.Wait()
		elapsed := time.Since(start)
		b.StopTimer()

		reportLatencyMetrics(b, samples, elapsed, b.N)
		b.ReportMetric(float64(pgTxns.Load()), "pg_txns")
		b.ReportMetric(1.0, "tx_reduction_x")
	})

	b.Run("CoalesceSharded16_C32", func(b *testing.B) {
		pool := storetest.New(b, "INSERT INTO public.tenants (id, name, region) VALUES ('acme', 'Acme Corp', 'eu')")
		const concurrency = 32
		var pgTxns atomic.Int64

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

				if _, flushErr = tx.Exec(ctx, `SELECT set_config('app.tenant', $1, true)`, tenant); flushErr != nil {
					return flushErr
				}
				ids := make([]string, 0, len(batch))
				postIDs := make([]string, 0, len(batch))
				buckets := make([]int32, 0, len(batch))
				counts := make([]int64, 0, len(batch))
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
				if flushErr = tx.Commit(ctx); flushErr != nil {
					return flushErr
				}
				pgTxns.Add(1)
				return nil
			},
		})
		if err != nil {
			b.Fatal(err)
		}
		ctx, cancel := context.WithCancel(b.Context())
		defer cancel()
		c.Start(ctx)

		deps := newDependencies(pool, nil)
		svc, err := service.NewServiceWithServices(deps, app.Services{
			LikeCoalescer: app.NewLikeCoalescer(&likeCoalescer{c: c}),
		})
		if err != nil {
			b.Fatal(err)
		}
		if err := svc.Start(b.Context()); err != nil {
			b.Fatal(err)
		}
		b.Cleanup(func() { _ = svc.Stop(context.WithoutCancel(b.Context())) })

		srv := httptest.NewServer(svc.HTTP)
		b.Cleanup(srv.Close)
		client := &http.Client{
			Transport: &http.Transport{MaxIdleConnsPerHost: concurrency * 2},
		}

		var mu sync.Mutex
		samples := make([]int64, 0, b.N)
		var idx atomic.Int64
		var wg sync.WaitGroup

		b.ResetTimer()
		start := time.Now()
		for range concurrency {
			wg.Add(1)
			go func() {
				defer wg.Done()
				local := make([]int64, 0, 64)
				for {
					n := idx.Add(1)
					if n > int64(b.N) {
						break
					}
					t0 := time.Now()
					req, reqErr := http.NewRequestWithContext(b.Context(), http.MethodPost, srv.URL+"/api/v1/tenants/acme/posts/viral-bench/likes", bytes.NewReader([]byte(`{"delta":1}`)))
					if reqErr != nil {
						b.Error(reqErr)
						return
					}
					req.Header.Set("Authorization", "Bearer acme-token")
					req.Header.Set("Content-Type", "application/json")
					resp, doErr := client.Do(req)
					if doErr != nil {
						b.Error(doErr)
						return
					}
					_, _ = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
					if resp.StatusCode != http.StatusOK {
						b.Errorf("unexpected status %d", resp.StatusCode)
						return
					}
					local = append(local, time.Since(t0).Nanoseconds())
				}
				mu.Lock()
				samples = append(samples, local...)
				mu.Unlock()
			}()
		}
		wg.Wait()
		if closeErr := c.Close(b.Context()); closeErr != nil {
			b.Fatal(closeErr)
		}
		elapsed := time.Since(start)
		b.StopTimer()

		txCount := pgTxns.Load()
		if txCount == 0 {
			txCount = 1
		}
		reportLatencyMetrics(b, samples, elapsed, b.N)
		b.ReportMetric(float64(txCount), "pg_txns")
		b.ReportMetric(float64(b.N)/float64(txCount), "tx_reduction_x")
	})
}

// ── Benchmark 02: Wire Protocol Truth Test (REST JSON vs. Connect Protobuf vs. Binary HTTP/2 gRPC) ──

func Benchmark02WireProtocol(b *testing.B) {
	openapi, err := os.ReadFile("../openapi.json")
	if err != nil {
		b.Fatal(err)
	}
	anatomy, err := os.ReadFile("../anatomy.json")
	if err != nil {
		b.Fatal(err)
	}
	gw, err := mtcgrpc.NewGateway(mtcgrpc.GatewayConfig{
		OpenAPI: openapi,
		Anatomy: anatomy,
		Package: "blueprints.v1",
	})
	if err != nil {
		b.Fatal(err)
	}

	// Build a realistic 50-term SuggestTerms JSON payload (tests wire size + codec throughput).
	type termItem struct {
		Term   string `json:"term"`
		Weight int32  `json:"weight"`
	}
	items := make([]termItem, 50)
	for i := range items {
		items[i] = termItem{
			Term:   fmt.Sprintf("postgresql-17-force-rls-autocomplete-term-%02d", i),
			Weight: int32(1000 - i*10),
		}
	}
	suggestPayload, err := json.Marshal(map[string]any{"terms": items})
	if err != nil {
		b.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/catalog/suggest", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(suggestPayload)
	})

	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	srv := httptest.NewUnstartedServer(gw.Wrap(mux))
	srv.Config.Protocols = protocols
	srv.Start()
	b.Cleanup(srv.Close)

	op := gw.Schema().Operations["/blueprints.v1.Service/SuggestTerms"]
	reqMsg := dynamicpb.NewMessage(op.RequestDesc)
	reqMsg.Set(op.RequestDesc.Fields().ByName("prefix"), protoreflect.ValueOfString("postgresql"))
	reqMsg.Set(op.RequestDesc.Fields().ByName("limit"), protoreflect.ValueOfInt32(50))
	protoReqBytes, err := proto.Marshal(reqMsg)
	if err != nil {
		b.Fatal(err)
	}

	var frameLen uint32
	if n := len(protoReqBytes); n >= 0 && n <= math.MaxUint32 {
		frameLen = uint32(n)
	} else {
		b.Fatalf("proto payload out of range: %d", n)
	}
	var grpcFrame bytes.Buffer
	grpcFrame.WriteByte(0)
	if writeErr := binary.Write(&grpcFrame, binary.BigEndian, frameLen); writeErr != nil {
		b.Fatal(writeErr)
	}
	grpcFrame.Write(protoReqBytes)
	grpcReqBytes := grpcFrame.Bytes()

	b.Run("REST_JSON_H1_50Terms", func(b *testing.B) {
		client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 16}}
		samples := make([]int64, 0, b.N)
		var respBytes int
		b.ReportAllocs()
		b.ResetTimer()
		start := time.Now()
		for range b.N {
			t0 := time.Now()
			req, reqErr := http.NewRequestWithContext(b.Context(), http.MethodGet, srv.URL+"/api/v1/catalog/suggest?prefix=postgresql&limit=50", nil)
			if reqErr != nil {
				b.Fatal(reqErr)
			}
			resp, doErr := client.Do(req)
			if doErr != nil {
				b.Fatal(doErr)
			}
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr != nil || resp.StatusCode != http.StatusOK {
				b.Fatalf("REST status=%d err=%v", resp.StatusCode, readErr)
			}
			respBytes = len(body)
			samples = append(samples, time.Since(t0).Nanoseconds())
		}
		elapsed := time.Since(start)
		b.StopTimer()
		reportLatencyMetrics(b, samples, elapsed, b.N)
		b.ReportMetric(float64(respBytes), "wire_resp_B")
	})

	b.Run("Connect_Proto_H1_50Terms", func(b *testing.B) {
		client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 16}}
		samples := make([]int64, 0, b.N)
		var respBytes int
		b.ReportAllocs()
		b.ResetTimer()
		start := time.Now()
		for range b.N {
			t0 := time.Now()
			req, reqErr := http.NewRequestWithContext(b.Context(), http.MethodPost, srv.URL+"/blueprints.v1.Service/SuggestTerms", bytes.NewReader(protoReqBytes))
			if reqErr != nil {
				b.Fatal(reqErr)
			}
			req.Header.Set("Content-Type", "application/proto")
			resp, doErr := client.Do(req)
			if doErr != nil {
				b.Fatal(doErr)
			}
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr != nil || resp.StatusCode != http.StatusOK {
				b.Fatalf("Connect proto status=%d err=%v", resp.StatusCode, readErr)
			}
			respBytes = len(body)
			samples = append(samples, time.Since(t0).Nanoseconds())
		}
		elapsed := time.Since(start)
		b.StopTimer()
		reportLatencyMetrics(b, samples, elapsed, b.N)
		b.ReportMetric(float64(respBytes), "wire_resp_B")
	})

	b.Run("GRPC_Binary_H2_50Terms", func(b *testing.B) {
		h2Protos := new(http.Protocols)
		h2Protos.SetUnencryptedHTTP2(true)
		client := &http.Client{Transport: &http.Transport{Protocols: h2Protos}}
		samples := make([]int64, 0, b.N)
		var respBytes int
		b.ReportAllocs()
		b.ResetTimer()
		start := time.Now()
		for range b.N {
			t0 := time.Now()
			req, reqErr := http.NewRequestWithContext(b.Context(), http.MethodPost, srv.URL+"/blueprints.v1.Service/SuggestTerms", bytes.NewReader(grpcReqBytes))
			if reqErr != nil {
				b.Fatal(reqErr)
			}
			req.Header.Set("Content-Type", "application/grpc")
			resp, doErr := client.Do(req)
			if doErr != nil {
				b.Fatal(doErr)
			}
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr != nil || resp.StatusCode != http.StatusOK {
				b.Fatalf("gRPC H2 status=%d err=%v", resp.StatusCode, readErr)
			}
			respBytes = len(body)
			samples = append(samples, time.Since(t0).Nanoseconds())
		}
		elapsed := time.Since(start)
		b.StopTimer()
		reportLatencyMetrics(b, samples, elapsed, b.N)
		b.ReportMetric(float64(respBytes), "wire_resp_B")
	})
}

// ── Benchmark 03: Polyglot Compute Crossover (Pure Go vs. 5.2 KB Blood wasm32 via wazero) ──

func pureGoScoreDispatch(driverLatE6, driverLonE6, riderLatE6, riderLonE6 int32, activeDrivers, pendingRiders uint32) circle3.DispatchScore {
	absDiff := func(a, b int32) uint64 {
		d := int64(a) - int64(b)
		if d < 0 {
			return uint64(-d)
		}
		return uint64(d)
	}
	isqrt := func(n uint64) uint64 {
		if n < 2 {
			return n
		}
		x := n
		y := (x + 1) / 2
		for y < x {
			x = y
			y = (x + n/x) / 2
		}
		return x
	}
	dlat := (absDiff(driverLatE6, riderLatE6) * 11132) / 100_000
	dlon := (absDiff(driverLonE6, riderLonE6) * 7900) / 100_000
	dist := min(isqrt(dlat*dlat+dlon*dlon), 0x00ff_ffff)
	eta := min(45+dist/9, 0x000f_ffff)
	drivers := max(uint64(activeDrivers), 1)
	riders := uint64(pendingRiders)
	surge := uint64(10_000)
	if riders > drivers {
		surge = min(10_000+((riders-drivers)*2500)/drivers, 35_000)
	}
	return circle3.DispatchScore{DistanceMeters: dist, ETASeconds: eta, SurgeBps: surge}
}

func pureGoScorePrefixRank(prefix, term string, baseWeight uint32) uint64 {
	lower := func(b byte) byte {
		if b >= 'A' && b <= 'Z' {
			return b + 32
		}
		return b
	}
	plen := len(prefix)
	tlen := len(term)
	if plen == 0 || tlen == 0 {
		return 0
	}
	w := uint64(baseWeight)
	if plen <= tlen {
		isPrefix := true
		for i := range plen {
			if lower(prefix[i]) != lower(term[i]) {
				isPrefix = false
				break
			}
		}
		if isPrefix {
			if plen == tlen {
				return 100_000 + w*10
			}
			diff := tlen - plen
			var extra uint64
			if diff > 0 {
				extra = min(uint64(diff), 10_000)
			}
			return 50_000 + w*10 - extra
		}
	}
	pi, ti, gaps := 0, 0, uint64(0)
	for pi < plen && ti < tlen {
		if lower(prefix[pi]) == lower(term[ti]) {
			pi++
		} else if pi > 0 {
			gaps++
		}
		ti++
	}
	if pi == plen {
		return 10_000 + w*5 - min(gaps*50, 5_000)
	}
	return 0
}

func Benchmark03PolyglotComputeCrossover(b *testing.B) {
	b.Run("PureGo_Dispatch", func(b *testing.B) {
		var sink circle3.DispatchScore
		b.ReportAllocs()
		for range b.N {
			sink = pureGoScoreDispatch(52_521_918, 13_413_215, 52_516_275, 13_377_704, 10, 20)
		}
		if sink.SurgeBps != 12_500 {
			b.Fatalf("unexpected surge %d", sink.SurgeBps)
		}
	})

	b.Run("PureGo_PrefixRank", func(b *testing.B) {
		var sink uint64
		b.ReportAllocs()
		for range b.N {
			sink = pureGoScorePrefixRank("pgtr", "postgres-trigram", 700)
		}
		if sink == 0 {
			b.Fatal("expected non-zero score")
		}
	})

	if _, err := exec.LookPath("blood"); err != nil {
		b.Skipf("blood not on PATH: %v", err)
	}
	if _, err := exec.LookPath("wasm-ld"); err != nil {
		b.Skipf("wasm-ld not on PATH: %v", err)
	}

	kernelDir, err := filepath.Abs("../polyglot/blood/kernel")
	if err != nil {
		b.Fatal(err)
	}
	kernelRoot, err := os.OpenRoot(kernelDir)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		_ = kernelRoot.Remove("mtc_blood_kernel.wasm")
		_ = kernelRoot.Close()
	})
	buildCmd := exec.CommandContext(b.Context(), "blood", "build", "mtc_blood_kernel.root", "-o", "mtc_blood_kernel.wasm", "--emit", "cdylib", "--target", "wasm32-unknown-unknown")
	buildCmd.Dir = kernelDir
	if out, buildErr := buildCmd.CombinedOutput(); buildErr != nil {
		b.Fatalf("blood wasm build failed: %v\n%s", buildErr, string(out))
	}
	wasmBytes, err := kernelRoot.ReadFile("mtc_blood_kernel.wasm")
	if err != nil {
		b.Fatal(err)
	}
	kernel, err := circle3.NewBloodWasmKernel(b.Context(), wasmBytes)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = kernel.Close(context.WithoutCancel(b.Context())) })

	b.Run("BloodWasm_Wazero_Dispatch", func(b *testing.B) {
		var sink circle3.DispatchScore
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			var callErr error
			sink, callErr = kernel.ScoreDispatch(b.Context(), 52_521_918, 13_413_215, 52_516_275, 13_377_704, 10, 20)
			if callErr != nil {
				b.Fatal(callErr)
			}
		}
		if sink.SurgeBps != 12_500 {
			b.Fatalf("unexpected surge %d", sink.SurgeBps)
		}
	})

	b.Run("BloodWasm_Wazero_PrefixRank", func(b *testing.B) {
		var sink uint64
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			var callErr error
			sink, callErr = kernel.ScorePrefixRank(b.Context(), "pgtr", "postgres-trigram", 700)
			if callErr != nil {
				b.Fatal(callErr)
			}
		}
		if sink == 0 {
			b.Fatal("expected non-zero score")
		}
	})
}

// ── Benchmark 04: mtc Core Zero-Reflection work:"ask" HTTP Dispatch (No Network / No DB) ──

type noopLikeCoalescer struct{}

func (noopLikeCoalescer) RecordLike(context.Context, string, string, int64) error { return nil }

func Benchmark04MTCCoreAskDispatch(b *testing.B) {
	deps := platform.Dependencies{
		Deployment: platform.Deployment{Region: "eu"},
		Clock:      platform.WallClock{},
		Logger:     &fake.Logger{},
		Tokens: fake.Tokens{
			"acme-token": {UserID: "alice", Tenant: "acme", Grants: map[string][]string{"acme": {"read", "write"}}},
		},
	}
	svc, err := factory.BuildWithServices(deps, app.Services{
		LikeCoalescer: app.NewLikeCoalescer(noopLikeCoalescer{}),
	}, recordlike.Mount)
	if err != nil {
		b.Fatal(err)
	}

	if err := svc.Start(b.Context()); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = svc.Stop(context.WithoutCancel(b.Context())) })

	payload := []byte(`{"delta":1}`)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		req := httptest.NewRequestWithContext(b.Context(), http.MethodPost, "/api/v1/tenants/acme/posts/viral-1/likes", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer acme-token")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		svc.HTTP.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
	}
}
