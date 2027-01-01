package tables

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/store/internal/sqlc"
)

type TermSuggestion struct {
	Term   string
	Weight int32
}

func NewQueries(db platform.Tx) *sqlc.Queries {
	return sqlc.New(db.(sqlc.DBTX))
}

func SuggestTermsByPrefix(ctx context.Context, db platform.Tx, prefix string, lim int32) ([]TermSuggestion, error) {
	rows, err := NewQueries(db).SuggestTermsByPrefix(ctx, sqlc.SuggestTermsByPrefixParams{
		Prefix: prefix,
		Lim:    lim,
	})
	if err != nil {
		return nil, err
	}
	res := make([]TermSuggestion, len(rows))
	for i, r := range rows {
		res[i] = TermSuggestion{
			Term:   r.Term,
			Weight: r.Weight,
		}
	}
	return res, nil
}
