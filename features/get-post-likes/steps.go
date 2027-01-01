// Package getpostlikes provides the feature.
package getpostlikes

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	PostID string `json:"postId"`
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
	likes, err := tables.NewQueries(env.Tx).SumPostLikes(ctx, input.PostID)
	return Output{Likes: likes}, err
}
