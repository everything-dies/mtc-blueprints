package blueprints_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/internal/circle3"
	llmgateway "github.com/everything-dies/mtc-blueprints/services/llm-gateway"
	realtime "github.com/everything-dies/mtc-realtime"
	"github.com/everything-dies/mtc-realtime/pgbus"
)

type llmClient struct {
	c *circle3.OpenAIClient
}

func (l *llmClient) Complete(ctx context.Context, prompt string) (llmgateway.CompletionResult, error) {
	model, text, err := l.c.Complete(ctx, prompt)
	return llmgateway.CompletionResult{Model: model, Text: text}, err
}

func TestInference05ChatGPTStopGeneratingPG17(t *testing.T) {
	pool := requirePG(t)

	// Part A: Completion
	tokens := []string{"Hello", " ", "world", "!"}
	mockServer, _ := circle3.NewMockOpenAIServer(tokens, 0)
	t.Cleanup(mockServer.Close)

	openAIClient := circle3.NewOpenAIClient(circle3.LLMConfig{
		BaseURL: mockServer.URL,
		APIKey:  "test-key",
		Model:   "gpt-4",
	})

	svcs := app.Services{
		LlmGateway: app.NewLlmGateway(&llmClient{c: openAIClient}),
	}
	server := startService(t, pool, svcs, nil)

	resp := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/prompts/complete", "acme-token", `{"prompt": "Say hello"}`)
	if resp.StatusCode != http.StatusAccepted {
		_ = resp.Body.Close()
		t.Fatalf("expected 202 Accepted, got %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	_ = resp.Body.Close()
	if loc == "" {
		t.Fatal("expected Location header on tracked 202 response")
	}

	waitTracked(t, server.Client(), server.URL+loc, "acme-token")

	admin := storetest.Admin(t, pool)
	var completionText, completionModel string
	err := admin.QueryRow(t.Context(), "SELECT response_text, model_name FROM public.prompt_completions WHERE prompt_text = 'Say hello' AND tenant = 'acme'").Scan(&completionText, &completionModel)
	if err != nil {
		t.Fatal(err)
	}
	if completionText != "Hello world!" || completionModel != "gpt-4" {
		t.Fatalf("unexpected completion: %q, %q", completionText, completionModel)
	}

	// Part B: Realtime Cancellation
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	busA, err := pgbus.NewBus(pool, pgbus.Config{Channel: "realtime_inference", Origin: "A"})
	if err != nil {
		t.Fatal(err)
	}
	hubA := realtime.NewHub(realtime.HubConfig{BufferSize: 100, EventBus: busA, CancelBus: busA})
	if startErr := busA.Start(ctx, hubA); startErr != nil {
		t.Fatal(startErr)
	}
	t.Cleanup(func() { _ = busA.Close(context.Background()) })
	t.Cleanup(func() { _ = hubA.Close(context.Background()) })

	busB, err := pgbus.NewBus(pool, pgbus.Config{Channel: "realtime_inference", Origin: "B"})
	if err != nil {
		t.Fatal(err)
	}
	hubB := realtime.NewHub(realtime.HubConfig{BufferSize: 100, EventBus: busB, CancelBus: busB})
	if startErr := busB.Start(ctx, hubB); startErr != nil {
		t.Fatal(startErr)
	}
	t.Cleanup(func() { _ = busB.Close(context.Background()) })
	t.Cleanup(func() { _ = hubB.Close(context.Background()) })

	mockStreamServer, upstreamCanceled := circle3.NewMockOpenAIServer(tokens, 50*time.Millisecond)
	t.Cleanup(mockStreamServer.Close)

	streamClient := circle3.NewOpenAIClient(circle3.LLMConfig{
		BaseURL: mockStreamServer.URL,
		APIKey:  "test-key",
		Model:   "gpt-4",
	})

	var wg sync.WaitGroup
	wg.Add(1)

	var streamErr error
	var tokenCount atomic.Int32

	go func() {
		defer wg.Done()
		watchCtx, stopWatch := hubA.WatchCancel(ctx, "acme", "gen-99")
		defer stopWatch()

		_, streamErr = streamClient.Stream(watchCtx, "Say hello", func(token string) error {
			c := tokenCount.Add(1)
			if c == 2 {
				// Fire cancel from B once 2 tokens arrived
				_ = hubB.Cancel(ctx, "acme", "gen-99")
			}
			return nil
		})
	}()

	wg.Wait()

	if streamErr == nil || (!errors.Is(streamErr, realtime.ErrStreamCanceled) && !errors.Is(streamErr, context.Canceled)) {
		t.Fatalf("expected stream to be canceled, got %v", streamErr)
	}
	if !upstreamCanceled.Load() {
		t.Fatal("expected upstream to observe cancellation")
	}

	// Verify globex is untouched
	watchCtxG, stopWatchG := hubA.WatchCancel(ctx, "globex", "gen-99")
	defer stopWatchG()
	if watchCtxG.Err() != nil {
		t.Fatal("expected globex to be unaffected")
	}
}
