package circle2

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	rag "github.com/everything-dies/mtc-rag"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestWithTenantTx_EmptyTenant(t *testing.T) {
	err := withTenantTx(context.Background(), &pgxpool.Pool{}, "", func(tx pgx.Tx) error {
		return nil
	})
	if !errors.Is(err, ErrEmptyTenant) {
		t.Fatalf("expected ErrEmptyTenant, got %v", err)
	}
}

func TestRagClassifyQuery(t *testing.T) {
	q1 := "NR-12"
	if rag.ClassifyQuery(q1).Kind != rag.QueryIdentifier {
		t.Errorf("expected QueryIdentifier for %q, got %v", q1, rag.ClassifyQuery(q1).Kind)
	}

	q2 := "how to fix latency"
	if rag.ClassifyQuery(q2).Kind != rag.QueryNatural {
		t.Errorf("expected QueryNatural for %q, got %v", q2, rag.ClassifyQuery(q2).Kind)
	}
}

func TestRagFuseRRFWeighted(t *testing.T) {
	lex := []rag.Candidate{{ID: "1", Score: 1.0}}
	dense := []rag.Candidate{{ID: "2", Score: 1.0}}

	fused := rag.FuseRRFWeighted(60, [][]rag.Candidate{lex, dense}, []float32{1.5, 0.5}) // identifier-like weights
	if len(fused) != 2 {
		t.Fatalf("expected 2 results, got %d", len(fused))
	}
	if fused[0].ID != "1" {
		t.Errorf("expected lexical result to be ranked higher for QueryIdentifier")
	}

	fusedNL := rag.FuseRRFWeighted(60, [][]rag.Candidate{lex, dense}, []float32{0.5, 1.5}) // natural-like weights
	if len(fusedNL) != 2 {
		t.Fatalf("expected 2 results, got %d", len(fusedNL))
	}
	if fusedNL[0].ID != "2" {
		t.Errorf("expected dense result to be ranked higher for QueryNaturalLanguage")
	}
}

func TestApplyLocalityHeaders(t *testing.T) {
	hints := LocalityHints{
		PromptCacheKey: "cache-key",
		AgentRole:      "planner",
		WorkflowID:     "wf-1",
		PrefixHash:     "hash123",
	}

	h := make(http.Header)
	ApplyLocalityHeaders(h, hints)

	if h.Get("X-Mtc-Locality-Key") != "cache-key" {
		t.Errorf("missing Locality-Key")
	}
	if h.Get("X-Mtc-Agent-Role") != "planner" {
		t.Errorf("missing Agent-Role")
	}
	if h.Get("X-Mtc-Workflow-Id") != "wf-1" {
		t.Errorf("missing Workflow-Id")
	}
	if h.Get("X-Mtc-Prefix-Hash") != "hash123" {
		t.Errorf("missing Prefix-Hash")
	}

	// never leaks the raw tenant string
	for k, vals := range h {
		for _, v := range vals {
			if strings.Contains(v, "tenant") {
				t.Errorf("header %s leaked tenant string: %s", k, v)
			}
		}
	}
}

func TestRenderBoardContext(t *testing.T) {
	charter := "You are a planner."
	posts1 := []BoardPost{
		{Seq: 1, AgentID: "A", Kind: "text", Body: "Hello"},
	}
	posts2 := []BoardPost{
		{Seq: 2, AgentID: "B", Kind: "text", Body: "World"},
		{Seq: 1, AgentID: "A", Kind: "text", Body: "Hello"},
	}

	ctx1, hash1 := RenderBoardContext(charter, posts1)
	ctx2, hash2 := RenderBoardContext(charter, posts2)

	if hash1 != hash2 {
		t.Errorf("expected stable prefixHash, got %s != %s", hash1, hash2)
	}

	if !strings.HasPrefix(ctx2, ctx1) {
		t.Errorf("expected ctx2 to have ctx1 as prefix")
	}
}

func TestComputeLocalityHints(t *testing.T) {
	secret := []byte("super-secret")

	h1, err := ComputeLocalityHints(secret, "tenantA", "wf-1", "planner", "system prompt")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	h2, _ := ComputeLocalityHints(secret, "tenantA", "wf-2", "planner", "system prompt")
	if h1.PromptCacheKey != h2.PromptCacheKey {
		t.Errorf("expected identical PromptCacheKey for same tenant/role/prefix, got %v != %v", h1.PromptCacheKey, h2.PromptCacheKey)
	}

	h3, _ := ComputeLocalityHints(secret, "tenantB", "wf-1", "planner", "system prompt")
	if h1.PromptCacheKey == h3.PromptCacheKey {
		t.Errorf("expected distinct PromptCacheKey for different tenant, got collision: %v", h1.PromptCacheKey)
	}

	// Fail-closed cases
	_, err = ComputeLocalityHints(nil, "tenantA", "wf-1", "planner", "system prompt")
	if err == nil {
		t.Errorf("expected error for empty secret")
	}
	_, err = ComputeLocalityHints(secret, "", "wf-1", "planner", "system prompt")
	if err == nil {
		t.Errorf("expected error for empty tenant")
	}
	_, err = ComputeLocalityHints(secret, "tenantA", "", "planner", "system prompt")
	if err == nil {
		t.Errorf("expected error for empty workflowID")
	}
	_, err = ComputeLocalityHints(secret, "tenantA", "wf-1", "", "system prompt")
	if err == nil {
		t.Errorf("expected error for empty agentRole")
	}
}
