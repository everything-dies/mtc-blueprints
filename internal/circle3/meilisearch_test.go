package circle3

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/everything-dies/mechanization-takes-command/platform"
)

func TestMeiliClient(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth != "Bearer test-key" {
			t.Errorf("missing or invalid auth header: %s", auth)
		}

		if r.Method == http.MethodPost && r.URL.Path == "/indexes" {
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(taskResp{TaskUID: 1, Status: "enqueued"})
			return
		}
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/settings/") {
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(taskResp{TaskUID: 2, Status: "enqueued"})
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/tasks/") {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(taskResp{TaskUID: 1, Status: "succeeded"})
			return
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/documents") {
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(taskResp{TaskUID: 3, Status: "enqueued"})
			return
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/search") {
			var req map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["filter"] != `tenant = "acme"` {
				t.Errorf("unexpected filter: %v", req["filter"])
			}
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"hits": []TermDoc{
					{ID: "1", Tenant: "acme", Term: "test", Weight: 10},
				},
			})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer ts.Close()

	client := NewMeiliClient(MeiliConfig{
		BaseURL: ts.URL,
		APIKey:  "test-key",
		Index:   "autocomplete",
	})

	ctx := context.Background()

	err := client.ConfigureIndex(ctx)
	if err != nil {
		t.Fatalf("ConfigureIndex failed: %v", err)
	}

	sink := client.Sink()
	out := platform.Outbound{
		Tenant: "acme",
		Body:   []byte(`{"id":"1", "term":"test", "weight":10}`),
	}
	err = sink.Send(ctx, out, platform.Delivery{})
	if err != nil {
		t.Fatalf("Sink.Send failed: %v", err)
	}

	docs, err := client.Suggest(ctx, "acme", "tes", 10)
	if err != nil {
		t.Fatalf("Suggest failed: %v", err)
	}
	if len(docs) != 1 || docs[0].Term != "test" {
		t.Errorf("unexpected docs: %v", docs)
	}

	_, err = client.Suggest(ctx, "acme\"", "tes", 10)
	if err == nil {
		t.Errorf("expected error on invalid tenant")
	}
}
