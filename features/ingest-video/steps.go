// Package ingestvideo provides the feature.
package ingestvideo

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	Title        string `json:"title"`
	RawObjectKey string `json:"rawObjectKey"`
}

type Output struct {
	VideoID string `json:"videoId"`
}

func Validate(input Input) error {
	if input.Title == "" {
		return platform.FieldError{Field: "title", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	id := env.NewID()
	row := tables.VideoAsset{
		Tenant:       env.Caller.Tenant,
		ID:           id,
		Title:        input.Title,
		RawObjectKey: input.RawObjectKey,
		Status:       "uploaded",
	}

	if _, err := tables.VideoAssets.Put(ctx, env.Tx, row, platform.Absent); err != nil {
		return Output{}, err
	}
	if err := env.Publish("video.uploaded", map[string]any{
		"videoId":      id,
		"rawObjectKey": input.RawObjectKey,
	}); err != nil {
		return Output{}, err
	}

	return Output{VideoID: id}, nil
}
