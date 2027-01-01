// Package updatedriverlocation provides the feature.
package updatedriverlocation

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/app"
)

type Input struct {
	Tenant   string  `json:"-" path:"tenant"`
	DriverID string  `json:"-" path:"driverId"`
	Lon      float64 `json:"lon"`
	Lat      float64 `json:"lat"`
}

type Output struct{}

func Validate(input Input) error {
	if input.DriverID == "" {
		return platform.FieldError{Field: "driverId", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Ask(ctx context.Context, services app.Services, input Input) (Output, error) {
	if services.LocationCoalescer == nil {
		return Output{}, platform.ErrUnavailable
	}
	updatedMS := services.Clock.Now().UnixMilli()
	err := services.LocationCoalescer.RecordLocation(ctx, input.Tenant, input.DriverID, input.Lon, input.Lat, updatedMS)
	return Output{}, err
}
