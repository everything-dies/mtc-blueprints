// Package completeprompt provides the feature.
package completeprompt

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	Prompt string `json:"prompt"`
}

type Prepared struct {
	Model string `json:"model"`
	Text  string `json:"text"`
}

type Output struct{}

func Validate(input Input) error {
	if input.Prompt == "" {
		return platform.FieldError{Field: "prompt", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Prepare(ctx context.Context, services app.Services, input Input) (Prepared, error) {
	if services.LlmGateway == nil {
		return Prepared{}, platform.ErrUnavailable
	}
	res, err := services.LlmGateway.Complete(ctx, input.Prompt)
	if err != nil {
		return Prepared{}, err
	}
	return Prepared{Model: res.Model, Text: res.Text}, nil
}

func Process(ctx context.Context, env factory.Env, input Input, p Prepared) error {
	id := env.NewID()
	row := tables.PromptCompletion{
		Tenant:       env.Caller.Tenant,
		ID:           id,
		PromptText:   input.Prompt,
		ModelName:    p.Model,
		ResponseText: p.Text,
	}
	_, err := tables.PromptCompletions.Put(ctx, env.Tx, row, platform.Absent)
	return err
}
