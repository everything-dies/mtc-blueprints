// Package holdreservation provides the feature.
package holdreservation

import (
	"context"
	"time"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	ListingID string `json:"-" path:"listingId"`
	GuestID   string `json:"guestId"`
	CheckIn   string `json:"checkIn"`
	CheckOut  string `json:"checkOut"`
}

type Output struct {
	ReservationID string `json:"reservationId"`
	Status        string `json:"status"`
}

func Validate(input Input) error {
	if input.ListingID == "" {
		return platform.FieldError{Field: "listingId", Message: "required"}
	}
	if _, err := time.Parse(time.DateOnly, input.CheckIn); err != nil {
		return platform.FieldError{Field: "checkIn", Message: "invalid format"}
	}
	if _, err := time.Parse(time.DateOnly, input.CheckOut); err != nil {
		return platform.FieldError{Field: "checkOut", Message: "invalid format"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	id := env.NewID()
	checkIn, _ := time.Parse(time.DateOnly, input.CheckIn)
	checkOut, _ := time.Parse(time.DateOnly, input.CheckOut)

	row := tables.Reservation{
		Tenant:    env.Caller.Tenant,
		ID:        id,
		ListingID: input.ListingID,
		GuestID:   input.GuestID,
		CheckIn:   checkIn,
		CheckOut:  checkOut,
		Status:    "held",
	}

	if _, err := tables.Reservations.Put(ctx, env.Tx, row, platform.Absent); err != nil {
		return Output{}, err
	}
	return Output{ReservationID: id, Status: "held"}, nil
}
