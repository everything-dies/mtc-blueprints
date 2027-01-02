package blueprints_test

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/internal/circle2"
	rag "github.com/everything-dies/mtc-rag"
	realtime "github.com/everything-dies/mtc-realtime"
	"github.com/everything-dies/mtc-realtime/pgbus"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type mockTokens struct{}

func (mockTokens) Verify(ctx context.Context, token string) (platform.Identity, error) {
	return platform.Identity{
		Tenant: token,
		UserID: "user1",
		Roles:  []string{"admin"},
		Grants: map[string][]string{token: {"read", "write"}},
	}, nil
}

func Test12BoundedBoardBudgetRealtimeAndRLS(t *testing.T) {
	pool := requirePG(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	busA, errA := pgbus.NewBus(pool, pgbus.Config{Origin: "replica-A"})
	if errA != nil {
		t.Fatalf("busA: %v", errA)
	}
	hubA := realtime.NewHub(realtime.HubConfig{EventBus: busA})
	if errStartA := busA.Start(ctx, hubA); errStartA != nil {
		t.Fatalf("busA.Start: %v", errStartA)
	}
	defer func() { _ = busA.Close(ctx) }()

	busB, errB := pgbus.NewBus(pool, pgbus.Config{Origin: "replica-B"})
	if errB != nil {
		t.Fatalf("busB: %v", errB)
	}
	hubB := realtime.NewHub(realtime.HubConfig{EventBus: busB, HistorySize: 10})
	if errStartB := busB.Start(ctx, hubB); errStartB != nil {
		t.Fatalf("busB.Start: %v", errStartB)
	}
	defer func() { _ = busB.Close(ctx) }()

	gwB := realtime.NewGateway(realtime.GatewayConfig{
		Tokens:  mockTokens{},
		Hub:     hubB,
		SSEPath: "/events",
	})
	mux := http.NewServeMux()
	mux.Handle("/", gwB.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})))
	srvB := httptest.NewServer(mux)
	defer func() {
		cancel()
		_ = hubB.Close(context.Background())
		srvB.CloseClientConnections()
		srvB.Close()
	}()

	board := circle2.NewSwarmBoard(pool, busA)

	tenant := "acme"
	boardID := "incident-42"

	// Create board
	if err := board.CreateBoard(ctx, tenant, boardID, "P1 Incident", 3); err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}

	// Subscribe replica B via SSE
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srvB.URL+"/events?topic=board:"+boardID, nil)
	req.Header.Set("Authorization", "Bearer "+tenant)

	resp, errReq := srvB.Client().Do(req)
	if errReq != nil {
		t.Fatalf("SSE connect: %v", errReq)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE connect expected 200 OK, got %d", resp.StatusCode)
	}

	reader := bufio.NewReader(resp.Body)
	eventsChan := make(chan string, 10)

	go func() {
		for {
			line, errR := reader.ReadString('\n')
			if errR != nil {
				return
			}
			if strings.HasPrefix(line, "data:") {
				eventsChan <- line
			}
		}
	}()

	// Small sleep to ensure SSE subscription is registered in HubB
	time.Sleep(100 * time.Millisecond)

	agents := []string{"planner", "auditor", "fixer"}
	for _, a := range agents {
		_, errP := board.Post(ctx, tenant, boardID, a, "", "finding", "found something")
		if errP != nil {
			t.Fatalf("Post: %v", errP)
		}
	}

	// 4th post should fail
	_, errLate := board.Post(ctx, tenant, boardID, "late-agent", "", "finding", "ignored")
	if !errors.Is(errLate, circle2.ErrBoardBudgetExhausted) {
		t.Fatalf("expected ErrBoardBudgetExhausted, got %v", errLate)
	}

	// Verify real-time events on B
	var received int
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()

loop:
	for {
		select {
		case <-eventsChan:
			received++
			if received == 3 {
				break loop
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for 3 events, got %d", received)
		}
	}

	// Verify RLS for globex
	var count int
	errRLS := withTestTx(ctx, pool, "globex", func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM public.agent_board_posts WHERE board_id = $1", boardID).Scan(&count)
	})
	if errRLS != nil {
		t.Fatalf("globex query: %v", errRLS)
	}
	if count != 0 {
		t.Errorf("globex RLS failed: got %d posts", count)
	}

	// Verify ComputeLocalityHints + RenderBoardContext on the live board posts
	var livePosts []circle2.BoardPost
	errList := withTestTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT id, board_id, seq, agent_id, owner_id, kind, body, consolidated FROM public.agent_board_posts WHERE board_id = $1 ORDER BY seq", boardID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p circle2.BoardPost
			if err := rows.Scan(&p.ID, &p.BoardID, &p.Seq, &p.AgentID, &p.OwnerID, &p.Kind, &p.Body, &p.Consolidated); err != nil {
				return err
			}
			livePosts = append(livePosts, p)
		}
		return rows.Err()
	})
	if errList != nil {
		t.Fatalf("list posts: %v", errList)
	}

	charter := "P1 Incident Charter"
	ctxStr, prefixHash := circle2.RenderBoardContext(charter, livePosts)
	if !strings.HasPrefix(ctxStr, charter) {
		t.Errorf("expected rendered context to have charter prefix")
	}

	hints, errHints := circle2.ComputeLocalityHints([]byte("secret"), tenant, "wf-1", "planner", charter)
	if errHints != nil {
		t.Fatalf("ComputeLocalityHints: %v", errHints)
	}
	if hints.PrefixHash != prefixHash {
		t.Errorf("prefix hash mismatch: %s != %s", hints.PrefixHash, prefixHash)
	}
}

func Test12CompletenessBarrierPreventsDroppedItems(t *testing.T) {
	pool := requirePG(t)
	ctx := context.Background()

	barrier := circle2.NewFanoutBarrier(pool)
	tenant := "acme"
	runID := "run-99"

	var keys []string
	for i := 0; i < 12; i++ {
		keys = append(keys, "shard-"+string(rune('A'+i)))
	}

	if err := barrier.OpenRun(ctx, tenant, runID, keys); err != nil {
		t.Fatalf("OpenRun: %v", err)
	}

	var wg sync.WaitGroup
	var successes int32

	// Complete 11 items concurrently + 3 duplicates
	for i := 0; i < 11; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := barrier.CompleteItem(ctx, tenant, runID, keys[idx], "worker-1", "{}")
			if err == nil {
				atomic.AddInt32(&successes, 1)
			}
		}(i)
	}
	for i := 0; i < 3; i++ { // duplicates of first 3
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _ = barrier.CompleteItem(ctx, tenant, runID, keys[idx], "worker-1", "{}")
		}(i)
	}
	wg.Wait()

	if successes != 11 {
		t.Fatalf("expected 11 distinct completions, got %d", successes)
	}

	_, errF := barrier.Finalize(ctx, tenant, runID)
	if !errors.Is(errF, circle2.ErrBarrierIncomplete) {
		t.Fatalf("expected ErrBarrierIncomplete, got %v", errF)
	}

	status, errC := barrier.CompleteItem(ctx, tenant, runID, keys[11], "worker-1", "{}")
	if errC != nil {
		t.Fatalf("CompleteItem 12: %v", errC)
	}
	if status != circle2.FanoutStatusCompleted {
		t.Fatalf("expected status completed, got %v", status)
	}

	_, errF2 := barrier.Finalize(ctx, tenant, runID)
	if errF2 != nil {
		t.Fatalf("Finalize should succeed, got %v", errF2)
	}
}

func Test12OfflineConsolidationAndAdaptiveRRFRecall(t *testing.T) {
	pool := requirePG(t)
	ctx := context.Background()

	board := circle2.NewSwarmBoard(pool, nil)
	tenant := "acme"
	boardID := "memory-board"

	if err := board.CreateBoard(ctx, tenant, boardID, "Offline Consolidation", 100); err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}

	posts := []string{
		"Encountered error code NR-12 in subsystem.",
		"Latency spikes noticed in api/v1/user.",
		"High CPU usage on worker node.",
		"S-2220 constraint violation.",
		"Database connections saturated.",
		"User reported 500 on checkout.",
	}
	for _, p := range posts {
		if _, err := board.Post(ctx, tenant, boardID, "agent-1", "", "log", p); err != nil {
			t.Fatalf("Post: %v", err)
		}
	}

	embedder := rag.HashEmbedder{}
	synthesize := func(in []circle2.BoardPost) []circle2.MemoryDraft {
		out := make([]circle2.MemoryDraft, 0, len(in))
		for _, p := range in {
			out = append(out, circle2.MemoryDraft{
				Title:   "Observation",
				Content: p.Body,
			})
		}
		return out
	}

	count, err := board.ConsolidateBoard(ctx, tenant, boardID, embedder, synthesize)
	if err != nil {
		t.Fatalf("ConsolidateBoard: %v", err)
	}
	if count != 6 {
		t.Fatalf("expected 6 consolidated, got %d", count)
	}

	count2, err2 := board.ConsolidateBoard(ctx, tenant, boardID, embedder, synthesize)
	if err2 != nil {
		t.Fatalf("ConsolidateBoard 2: %v", err2)
	}
	if count2 != 0 {
		t.Fatalf("expected idempotent consolidation to return 0, got %d", count2)
	}

	hits, errH := board.RecallMemory(ctx, tenant, boardID, "NR-12", embedder, 5)
	if errH != nil {
		t.Fatalf("RecallMemory: %v", errH)
	}
	if len(hits) == 0 {
		t.Fatalf("no hits for NR-12")
	}
	if hits[0].Content != "Encountered error code NR-12 in subsystem." {
		t.Errorf("expected NR-12 chunk to be #1, got: %v", hits[0].Content)
	}

	hitsNL, errNL := board.RecallMemory(ctx, tenant, boardID, "why is it so slow?", embedder, 5)
	if errNL != nil {
		t.Fatalf("RecallMemory NL: %v", errNL)
	}
	if len(hitsNL) == 0 {
		t.Fatalf("no hits for NL")
	}

	hitsGlobex, errG := board.RecallMemory(ctx, "globex", boardID, "NR-12", embedder, 5)
	if errG != nil {
		t.Fatalf("globex RecallMemory: %v", errG)
	}
	if len(hitsGlobex) != 0 {
		t.Errorf("expected 0 hits for globex, got %d", len(hitsGlobex))
	}
}

func withTestTx(ctx context.Context, pool *pgxpool.Pool, tenant string, fn func(pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant', $1, true)", tenant); err != nil {
		return err
	}

	return fn(tx)
}
