// Package suggestterms provides the feature.
package suggestterms

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	Prefix string `json:"prefix" query:"q"`
	Limit  int    `json:"limit" query:"limit"`
}

type Term struct {
	Term   string `json:"term"`
	Weight int32  `json:"weight"`
}

type Output struct {
	Terms []Term `json:"terms"`
}

func Validate(input Input) error {
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	lim := input.Limit
	if lim <= 0 {
		lim = 10
	}

	rows, err := tables.SuggestTermsByPrefix(ctx, env.Tx, input.Prefix, int32(lim))
	if err != nil {
		return Output{}, err
	}

	terms := make([]Term, len(rows))
	for i, r := range rows {
		terms[i] = Term{
			Term:   r.Term,
			Weight: r.Weight,
		}
	}

	return Output{Terms: terms}, nil
}
