package circle2

import (
	"context"
	"errors"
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
