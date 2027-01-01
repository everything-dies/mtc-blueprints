// Package initfilesync provides the feature.
package initfilesync

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	FilePath       string `json:"filePath"`
	ExpectedSHA256 string `json:"expectedSha256"`
}

type Output struct {
	FileID    string `json:"fileId"`
	ObjectKey string `json:"objectKey"`
	Status    string `json:"status"`
}

func Validate(input Input) error {
	if input.FilePath == "" {
		return platform.FieldError{Field: "filePath", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Steps(ctx context.Context, env factory.Env, input Input) (Output, error) {
	id := env.NewID()
	key := "files/" + id

	row := tables.SyncFile{
		Tenant:         env.Caller.Tenant,
		ID:             id,
		FilePath:       input.FilePath,
		ObjectKey:      key,
		ExpectedSha256: input.ExpectedSHA256,
		Status:         "pending",
	}

	if _, err := tables.SyncFiles.Put(ctx, env.Tx, row, platform.Absent); err != nil {
		return Output{}, err
	}

	return Output{
		FileID:    id,
		ObjectKey: key,
		Status:    "pending",
	}, nil
}
