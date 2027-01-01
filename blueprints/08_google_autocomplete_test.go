package blueprints_test

import (
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mechanization-takes-command/platform/storetest"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/internal/circle3"
)

func TestAutocomplete08GoogleOutboxToMeilisearchPG17(t *testing.T) {
	pool := requirePG(t)
	admin := storetest.Admin(t, pool)

	_, err := admin.Exec(t.Context(), `CREATE EXTENSION IF NOT EXISTS pg_trgm`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = admin.Exec(t.Context(), `CREATE INDEX IF NOT EXISTS catalog_terms_trgm_idx ON public.catalog_terms USING gin (term gin_trgm_ops)`)
	if err != nil {
		t.Fatal(err)
	}

	meiliURL := os.Getenv("MEILI_URL")
	sinks := make(map[string]platform.Sink)
	var meili *circle3.MeiliClient

	if meiliURL != "" {
		meili = circle3.NewMeiliClient(circle3.MeiliConfig{
			BaseURL: meiliURL,
			APIKey:  os.Getenv("MEILI_MASTER_KEY"),
			Index:   "catalog_terms",
		})
		if err := meili.ConfigureIndex(t.Context()); err != nil {
			t.Fatal(err)
		}
		sinks["search-indexer"] = meili.Sink()
	}

	svcs := app.Services{}
	server := startService(t, pool, svcs, sinks)

	// POST terms
	acmeTerms := []string{"postgresql", "postgis", "postgres-rls"}
	for _, term := range acmeTerms {
		resp := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/catalog/terms", "acme-token", `{"term": "`+term+`", "weight": 100}`)
		_ = resp.Body.Close()
	}

	globexTerms := []string{"postgres-secret"}
	for _, term := range globexTerms {
		resp := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/v1/catalog/terms", "globex-token", `{"term": "`+term+`", "weight": 100}`)
		_ = resp.Body.Close()
	}

	// Tier 1: GET suggest
	resp := doJSON(t, server.Client(), http.MethodGet, server.URL+"/api/v1/catalog/suggest?prefix=post", "acme-token", "")
	var out struct {
		Terms []struct {
			Term string `json:"term"`
		} `json:"terms"`
	}
	if decErr := json.NewDecoder(resp.Body).Decode(&out); decErr != nil {
		t.Fatal(decErr)
	}
	_ = resp.Body.Close()

	if len(out.Terms) != 3 {
		t.Fatalf("expected 3 acme terms, got %d", len(out.Terms))
	}
	gotAcme := make([]string, 0, len(out.Terms))
	for _, t := range out.Terms {
		gotAcme = append(gotAcme, t.Term)
	}
	sort.Strings(gotAcme)
	sort.Strings(acmeTerms)
	if strings.Join(gotAcme, ",") != strings.Join(acmeTerms, ",") {
		t.Fatalf("expected %v, got %v", acmeTerms, gotAcme)
	}

	// Tier 2: Real Meilisearch test (poll outbox delivery up to 15s)
	if meiliURL != "" {
		var docs []circle3.TermDoc
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			var qErr error
			docs, qErr = meili.Suggest(t.Context(), "acme", "postgrs", 10)
			if qErr == nil && len(docs) == 3 {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
		if len(docs) != 3 {
			t.Fatalf("expected 3 docs from meili, got %d", len(docs))
		}
		meiliGot := make([]string, 0, len(docs))
		for _, d := range docs {
			meiliGot = append(meiliGot, d.Term)
		}
		sort.Strings(meiliGot)
		if strings.Join(meiliGot, ",") != strings.Join(acmeTerms, ",") {
			t.Fatalf("expected meili %v, got %v", acmeTerms, meiliGot)
		}
	} else {
		t.Log("MEILI_URL unset, skipping Meilisearch assertion")
	}
}
