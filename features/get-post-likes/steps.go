// Package getpostlikes provides the feature.
package getpostlikes

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	PostID string `path:"postId"`
}

type Output struct {
	Likes int64 `json:"likes"`
}

func Validate(input Input) error {
	if input.PostID == "" {
		return platform.FieldError{Field: "postId", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	var total int64
	err := tables.PostLikeBuckets.Each(ctx, env.Tx, tables.PostLikeBuckets.C.PostID.Is(input.PostID), func(row tables.PostLikeBucket) bool {
		total += row.Delta
		return true
	})
	return Output{Likes: total}, err
}
