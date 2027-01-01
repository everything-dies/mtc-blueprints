// Package commitfilesync provides the feature.
package commitfilesync

import (
	"context"
	"errors"

	"github.com/everything-dies/mechanization-takes-command/factory"
	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/app"
	"github.com/everything-dies/mtc-blueprints/store/tables"
)

type Input struct {
	Tenant string `json:"tenant"`
	FileID string `json:"fileId"`
}

type Prepared struct {
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"sizeBytes"`
}

type Output struct{}

func Validate(input Input) error {
	if input.Tenant == "" {
		return platform.FieldError{Field: "tenant", Message: "required"}
	}
	if input.FileID == "" {
		return platform.FieldError{Field: "fileId", Message: "required"}
	}
	return nil
}

func Authorize(caller platform.Identity, input Input) error {
	if caller.Tenant != input.Tenant {
		return errors.New("tenant mismatch")
	}
	return nil
}

func Prepare(ctx context.Context, services app.Services, input Input) (Prepared, error) {
	if services.BlobGateway == nil {
		return Prepared{}, platform.ErrUnavailable
	}

	objectKey := "files/" + input.FileID
	res, err := services.BlobGateway.VerifyObject(ctx, input.Tenant, objectKey)
	if err != nil {
		return Prepared{}, err
	}

	return Prepared{
		SHA256:    res.SHA256,
		SizeBytes: res.SizeBytes,
	}, nil
}

func Process(ctx context.Context, env factory.Env, input Input, p Prepared) error {
	row, err := tables.SyncFiles.Get(ctx, env.Tx, input.FileID)
	if err != nil {
		return err
	}

	status := "committed"
	if row.ExpectedSha256 != p.SHA256 {
		status = "checksum_mismatch"
	}

	row.Status = status
	row.ActualSha256 = p.SHA256
	row.SizeBytes = p.SizeBytes

	_, err = tables.SyncFiles.Put(ctx, env.Tx, row, row.Version)
	return err
}
