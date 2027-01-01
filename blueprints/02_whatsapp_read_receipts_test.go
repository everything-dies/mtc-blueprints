package blueprints_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mechanization-takes-command/platform/fake"
	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	coalesce "github.com/everything-dies/mtc-coalesce"
	realtime "github.com/everything-dies/mtc-realtime"
	"github.com/everything-dies/mtc-realtime/pgbus"
	"github.com/jackc/pgx/v5"
)

type receiptCoalescer struct {
	c    *coalesce.Coalescer[int64]
	hubA *realtime.Hub
}

func (r *receiptCoalescer) AckReceipt(ctx context.Context, tenant, conversationID, participantID string, seq int64) error {
	id := conversationID + "#" + participantID
	err := r.c.Record(ctx, tenant, id, seq)
	if err != nil {
		return err
	}
	eventBody, _ := json.Marshal(map[string]any{"conversationId": conversationID, "participantId": participantID, "seq": seq})
	return r.hubA.Publish(ctx, realtime.Event{
		Tenant: tenant,
		Topic:  "receipts",
		ID:     id + fmt.Sprintf("-%d", seq),
		Type:   "receipt.acked",
		Data:   json.RawMessage(eventBody),
	})
}

func TestReceipts02WhatsAppCrossReplicaPG17(t *testing.T) {
	pool := requirePG(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	busA, err := pgbus.NewBus(pool, pgbus.Config{Channel: "realtime_receipts", Origin: "A"})
	if err != nil {
		t.Fatal(err)
	}
	hubA := realtime.NewHub(realtime.HubConfig{BufferSize: 100, EventBus: busA, CancelBus: busA})
	if startErr := busA.Start(ctx, hubA); startErr != nil {
		t.Fatal(startErr)
	}
	t.Cleanup(func() { _ = busA.Close(context.Background()) })

	busB, err := pgbus.NewBus(pool, pgbus.Config{Channel: "realtime_receipts", Origin: "B"})
	if err != nil {
		t.Fatal(err)
	}
	hubB := realtime.NewHub(realtime.HubConfig{BufferSize: 100, EventBus: busB, CancelBus: busB})
	if startErr := busB.Start(ctx, hubB); startErr != nil {
		t.Fatal(startErr)
	}
	t.Cleanup(func() { _ = busB.Close(context.Background()) })

	c, err := coalesce.New(coalesce.Config[int64]{
		MaxKeys:       10000,
		MaxBatchSize:  1000,
		FlushInterval: 100 * time.Millisecond,
		FlushTimeout:  5 * time.Second,
		Shards:        1,
		Merge:         coalesce.MaxInt64,
		Flush: func(ctx context.Context, tenant string, batch []coalesce.Entry[int64]) error {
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

			ids := make([]string, 0, len(batch))
			conversationIDs := make([]string, 0, len(batch))
			participantIDs := make([]string, 0, len(batch))
			seqs := make([]int64, 0, len(batch))

			for _, e := range batch {
				parts := strings.Split(e.ID, "#")
				ids = append(ids, e.ID)
				conversationIDs = append(conversationIDs, parts[0])
				participantIDs = append(participantIDs, parts[1])
				seqs = append(seqs, e.Value)
			}

			_, err = tx.Exec(ctx, `
				INSERT INTO public.chat_read_cursors (tenant, id, conversation_id, participant_id, last_read_seq)
				SELECT current_setting('app.tenant', true), id, conversation_id, participant_id, last_read_seq
				FROM UNNEST($1::text[], $2::text[], $3::text[], $4::bigint[]) AS t(id, conversation_id, participant_id, last_read_seq)
				ON CONFLICT (tenant, id) DO UPDATE SET last_read_seq = GREATEST(public.chat_read_cursors.last_read_seq, EXCLUDED.last_read_seq)
			`, ids, conversationIDs, participantIDs, seqs)
			if err != nil {
				return err
			}
			return tx.Commit(ctx)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	c.Start(ctx)
	defer func() { _ = c.Close(context.Background()) }()

	svcsA := app.Services{ReceiptCoalescer: app.NewReceiptCoalescer(&receiptCoalescer{c: c, hubA: hubA})}
	serverA := startService(t, pool, svcsA, nil)

	gatewayB := realtime.NewGateway(realtime.GatewayConfig{
		Hub:     hubB,
		SSEPath: "/sse",
		Tokens: fake.Tokens{
			"acme-token": {UserID: "alice", Tenant: "acme", Grants: map[string][]string{"acme": {"read", "write"}}},
		},
		AuthorizeTopic: func(_ context.Context, _ platform.Identity, _ string) error { return nil },
	})
	serverB := httptest.NewServer(gatewayB.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})))

	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, serverB.URL+"/sse?topic=receipts", nil)
	sseReq.Header.Set("Authorization", "Bearer acme-token")
	sseReq.Header.Set("Accept", "text/event-stream")
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sseResp.Body.Close() }()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("expected SSE 200, got %d", sseResp.StatusCode)
	}

	eventCh := make(chan string, 10)
	go func() {
		scanner := bufio.NewScanner(sseResp.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data: ") {
				eventCh <- strings.TrimPrefix(line, "data: ")
			}
		}
	}()

	seqs := []int64{5, 12, 7, 20, 14}
	for _, s := range seqs {
		resp := doJSON(t, serverA.Client(), http.MethodPost, serverA.URL+"/api/v1/tenants/acme/conversations/room-1/receipts", "acme-token", fmt.Sprintf(`{"participantId": "p-1", "seq": %d}`, s))
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			t.Fatalf("ack-read-receipt status %d", resp.StatusCode)
		}
		_ = resp.Body.Close()
	}

	err = c.Close(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	admin := storetest.Admin(t, pool)
	var maxSeq int64
	err = admin.QueryRow(ctx, "SELECT last_read_seq FROM public.chat_read_cursors WHERE conversation_id = 'room-1' AND participant_id = 'p-1' AND tenant = 'acme'").Scan(&maxSeq)
	if err != nil {
		t.Fatal(err)
	}
	if maxSeq != 20 {
		t.Fatalf("expected max seq 20, got %d", maxSeq)
	}

	var found20 bool
	for i := 0; i < len(seqs); i++ {
		select {
		case evt := <-eventCh:
			var envelope struct {
				Seq  int64 `json:"seq"`
				Data struct {
					Seq int64 `json:"seq"`
				} `json:"data"`
			}
			_ = json.Unmarshal([]byte(evt), &envelope)
			if envelope.Seq == 20 || envelope.Data.Seq == 20 {
				found20 = true
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timeout waiting for SSE events")
		}
	}
	if !found20 {
		t.Fatal("expected to receive event for seq 20")
	}

	_ = hubB.Close(t.Context())
	serverB.Close()
	_ = hubA.Close(t.Context())
}
