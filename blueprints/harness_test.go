package blueprints_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mechanization-takes-command/platform/fake"
	"github.com/everything-dies/mechanization-takes-command/platform/postgres"
	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/service"
	"github.com/jackc/pgx/v5/pgxpool"
)

var migrations = os.DirFS("../store/migrations")

func TestMain(m *testing.M) {
	if os.Getenv("STORETEST_DATABASE_URL") == "" {
		os.Exit(m.Run())
	}
	storetest.Run(m, migrations)
}

func requirePG(t *testing.T) *pgxpool.Pool {
	if os.Getenv("STORETEST_DATABASE_URL") == "" {
		t.Skip("STORETEST_DATABASE_URL unset")
	}
	return storetest.New(t, "INSERT INTO public.tenants (id, name, region) VALUES ('acme', 'Acme Corp', 'eu'), ('globex', 'Globex Corp', 'eu')")
}

type sinkMap map[string]platform.Sink

func (m sinkMap) Lookup(name string) (platform.Sink, bool) {
	s, ok := m[name]
	return s, ok
}

func startService(t *testing.T, pool *pgxpool.Pool, svcs app.Services, sinks map[string]platform.Sink) *httptest.Server {
	db := postgres.New(pool, postgres.WithMigrations(migrations))
	deps := platform.Dependencies{
		Store:  db,
		Clock:  fake.NewClock(),
		Logger: &fake.Logger{},
		Tokens: fake.Tokens{
			"acme-token":   {UserID: "alice", Tenant: "acme", Grants: map[string][]string{"acme": {"read", "write"}}},
			"globex-token": {UserID: "bob", Tenant: "globex", Grants: map[string][]string{"globex": {"read", "write"}}},
		},
		Sinks: sinkMap(sinks),
	}
	svc, err := service.NewServiceWithServices(deps, svcs)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := svc.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	server := httptest.NewServer(svc.HTTP)
	t.Cleanup(server.Close)
	return server
}

func doJSON(t *testing.T, client *http.Client, method, url, token string, body string) *http.Response {
	var req *http.Request
	var err error
	if body != "" {
		req, err = http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	} else {
		req, err = http.NewRequestWithContext(t.Context(), method, url, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func waitTracked(t *testing.T, client *http.Client, url, token string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		resp := doJSON(t, client, http.MethodGet, url, token, "")
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			t.Fatalf("waitTracked %s: unexpected status %d", url, resp.StatusCode)
		}
		var out struct {
			State string `json:"state"`
			Error string `json:"error"`
		}
		if decErr := json.NewDecoder(resp.Body).Decode(&out); decErr != nil {
			_ = resp.Body.Close()
			t.Fatal(decErr)
		}
		_ = resp.Body.Close()
		if out.State == "succeeded" || out.State == "done" {
			return
		}
		if out.State == "failed" {
			t.Fatalf("waitTracked %s failed: %s", url, out.Error)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("waitTracked %s timed out waiting for completion", url)
}
