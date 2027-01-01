// Package suggestterms provides the feature.
package suggestterms

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mechanization-takes-command/store"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	Prefix string `query:"prefix"`
	Limit  int    `query:"limit"`
}

type Term struct {
	Term   string `json:"term"`
	Weight int32  `json:"weight"`
}

type Output struct {
	Terms []Term `json:"terms"`
}

func Validate(Input) error { return nil }

func Authorize(platform.Identity, Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	lim := input.Limit
	if lim <= 0 {
		lim = 10
	}
	prefix := strings.ToLower(strings.TrimSpace(input.Prefix))

	var matched []Term
	err := tables.CatalogTerms.Each(ctx, env.Tx, store.All[tables.CatalogTerm](), func(row tables.CatalogTerm) bool {
		if prefix == "" || strings.HasPrefix(strings.ToLower(row.Term), prefix) {
			matched = append(matched, Term{
				Term:   row.Term,
				Weight: row.Weight,
			})
		}
		return true
	})
	if err != nil {
		return Output{}, err
	}

	slices.SortFunc(matched, func(a, b Term) int {
		if c := cmp.Compare(b.Weight, a.Weight); c != 0 {
			return c
		}
		return cmp.Compare(a.Term, b.Term)
	})
	if len(matched) > lim {
		matched = matched[:lim]
	}

	return Output{Terms: matched}, nil
}
