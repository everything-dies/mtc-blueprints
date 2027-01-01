// Package indexcatalogterm provides the feature.
package indexcatalogterm

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	Term   string `json:"term"`
	Weight int32  `json:"weight"`
}

type Output struct {
	TermID string `json:"termId"`
}

func Validate(input Input) error {
	if input.Term == "" {
		return platform.FieldError{Field: "term", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	id := env.NewID()
	row := tables.CatalogTerm{
		Tenant: env.Caller.Tenant,
		ID:     id,
		Term:   input.Term,
		Weight: input.Weight,
	}

	if _, err := tables.CatalogTerms.Put(ctx, env.Tx, row, platform.Absent); err != nil {
		return Output{}, err
	}
	if err := env.Publish("catalog.term.indexed", map[string]any{
		"id":     id,
		"term":   input.Term,
		"weight": input.Weight,
	}); err != nil {
		return Output{}, err
	}

	return Output{TermID: id}, nil
}
