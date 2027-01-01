package circle3

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOpenAIClient_Complete(t *testing.T) {
	tokens := []string{"hello", " ", "world"}
	ts, _ := NewMockOpenAIServer(tokens, 0)
	defer ts.Close()

	client := NewOpenAIClient(LLMConfig{
		BaseURL: ts.URL,
		APIKey:  "test-key",
		Model:   "gpt-4",
	})

	model, text, err := client.Complete(context.Background(), "say hello")
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if model != "gpt-4" {
		t.Errorf("expected model gpt-4, got %s", model)
	}
	if text != "hello world" {
		t.Errorf("expected text 'hello world', got %q", text)
	}
}

func TestOpenAIClient_Stream(t *testing.T) {
	tokens := []string{"hello", " ", "world", "!"}
	ts, canceled := NewMockOpenAIServer(tokens, 10*time.Millisecond)
	defer ts.Close()

	client := NewOpenAIClient(LLMConfig{
		BaseURL: ts.URL,
		APIKey:  "test-key",
		Model:   "gpt-4",
	})

	var received []string
	count, err := client.Stream(context.Background(), "say hello", func(token string) error {
		received = append(received, token)
		return nil
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if count != 4 {
		t.Errorf("expected 4 tokens, got %d", count)
	}
	if strings.Join(received, "") != "hello world!" {
		t.Errorf("expected 'hello world!', got %q", strings.Join(received, ""))
	}
	if canceled.Load() {
		t.Errorf("expected upstream not canceled")
	}
}

func TestOpenAIClient_StreamCancel(t *testing.T) {
	tokens := []string{"hello", " ", "world", "!", " ", "extra"}
	ts, canceled := NewMockOpenAIServer(tokens, 50*time.Millisecond)
	defer ts.Close()

	client := NewOpenAIClient(LLMConfig{
		BaseURL: ts.URL,
		APIKey:  "test-key",
		Model:   "gpt-4",
	})

	ctx, cancel := context.WithCancel(context.Background())

	var received []string
	count, err := client.Stream(ctx, "say hello", func(token string) error {
		received = append(received, token)
		if len(received) == 2 {
			cancel()
		}
		return nil
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if count != 2 {
		t.Errorf("expected 2 tokens, got %d", count)
	}

	// Wait a bit for the server to observe cancellation
	time.Sleep(100 * time.Millisecond)

	if !canceled.Load() {
		t.Errorf("expected upstream canceled")
	}
}
