// Package saveplaybackcheckpoint provides the feature.
package saveplaybackcheckpoint

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/app"
)

type Input struct {
	Tenant      string `json:"-" path:"tenant"`
	MediaID     string `json:"-" path:"mediaId"`
	ProfileID   string `json:"profileId"`
	PositionSec int64  `json:"positionSec"`
	UpdatedMS   int64  `json:"updatedMs"`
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
	updatedMS := input.UpdatedMS
	if updatedMS <= 0 {
		updatedMS = services.Clock.Now().UnixMilli()
	}
	err := services.PlaybackCoalescer.SaveCheckpoint(ctx, input.Tenant, input.ProfileID, input.MediaID, input.PositionSec, updatedMS)
	return Output{}, err
}
