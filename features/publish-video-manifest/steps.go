// Package publishvideomanifest provides the feature.
package publishvideomanifest

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	VideoID        string `json:"-" path:"videoId"`
	ManifestKey    string `json:"manifestKey"`
	RenditionsJSON string `json:"renditionsJson"`
}

type Output struct{}

func Validate(input Input) error {
	if input.VideoID == "" {
		return platform.FieldError{Field: "videoId", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	row, err := tables.VideoAssets.Get(ctx, env.Tx, input.VideoID)
	if err != nil {
		return Output{}, err
	}

	row.ManifestKey = input.ManifestKey
	row.RenditionsJson = input.RenditionsJSON
	row.Status = "published"

	if _, err := tables.VideoAssets.Put(ctx, env.Tx, row, row.Version); err != nil {
		return Output{}, err
	}

	return Output{}, nil
}
