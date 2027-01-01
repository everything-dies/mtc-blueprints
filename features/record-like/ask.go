// Package recordlike provides the feature.
package recordlike

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/app"
)

type Input struct {
	Tenant string `json:"-" path:"tenant"`
	PostID string `json:"-" path:"postId"`
	Delta  int64  `json:"delta"`
}

type Output struct{}

func Validate(input Input) error {
	if input.PostID == "" {
		return platform.FieldError{Field: "postId", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Ask(ctx context.Context, services app.Services, input Input) (Output, error) {
	if services.LikeCoalescer == nil {
		return Output{}, platform.ErrUnavailable
	}
	err := services.LikeCoalescer.RecordLike(ctx, input.Tenant, input.PostID, input.Delta)
	return Output{}, err
}
