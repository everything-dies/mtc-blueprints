// Package ackreadreceipt provides the feature.
package ackreadreceipt

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/app"
)

type Input struct {
	Tenant         string `json:"-" path:"tenant"`
	ConversationID string `json:"-" path:"conversationId"`
	ParticipantID  string `json:"participantId"`
	Seq            int64  `json:"seq"`
}

type Output struct{}

func Validate(input Input) error {
	if input.ConversationID == "" {
		return platform.FieldError{Field: "conversationId", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Ask(ctx context.Context, services app.Services, input Input) (Output, error) {
	if services.ReceiptCoalescer == nil {
		return Output{}, platform.ErrUnavailable
	}
	err := services.ReceiptCoalescer.AckReceipt(ctx, input.Tenant, input.ConversationID, input.ParticipantID, input.Seq)
	return Output{}, err
}
