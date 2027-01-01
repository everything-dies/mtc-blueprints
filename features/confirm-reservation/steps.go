// Package confirmreservation provides the feature.
package confirmreservation

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	ReservationID   string `json:"-" path:"reservationId"`
	ExpectedVersion int64  `json:"expectedVersion"`
}

type Output struct{}

func Validate(input Input) error {
	if input.ReservationID == "" {
		return platform.FieldError{Field: "reservationId", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	row, err := tables.Reservations.Get(ctx, env.Tx, input.ReservationID)
	if err != nil {
		return Output{}, err
	}
	if row.Version != input.ExpectedVersion {
		return Output{}, platform.ErrConflict
	}
	row.Status = "confirmed"
	if _, err := tables.Reservations.Put(ctx, env.Tx, row, input.ExpectedVersion); err != nil {
		return Output{}, err
	}
	return Output{}, nil
}
