// Package saveplaybackcheckpoint provides the feature.
package saveplaybackcheckpoint

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/app"
)

type Input struct {
	MediaID     string `json:"mediaId"`
	ProfileID   string `json:"profileId"`
	PositionSec int64  `json:"positionSec"`
}

type Output struct{}

func Validate(input Input) error {
	if input.MediaID == "" {
		return platform.FieldError{Field: "mediaId", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Ask(ctx context.Context, services app.Services, input Input) (Output, error) {
	if services.PlaybackCoalescer == nil {
		return Output{}, platform.ErrUnavailable
	}
	tenant, _ := platform.TenantFromContext(ctx)
	updatedMS := services.Clock.Now().UnixMilli()
	err := services.PlaybackCoalescer.SaveCheckpoint(ctx, tenant, input.ProfileID, input.MediaID, input.PositionSec, updatedMS)
	return Output{}, err
}
