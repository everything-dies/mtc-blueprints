// Package presignfileupload provides the feature.
package presignfileupload

import (
	"context"

	"github.com/everything-dies/mechanization-takes-command/platform"
	"github.com/everything-dies/mtc-blueprints/app"
)

type Input struct {
	Tenant      string `json:"-" path:"tenant"`
	FileID      string `json:"-" path:"fileId"`
	ContentType string `json:"contentType"`
}

type Output struct {
	UploadURL string `json:"uploadUrl"`
	ObjectKey string `json:"objectKey"`
}

func Validate(input Input) error {
	if input.FileID == "" {
		return platform.FieldError{Field: "fileId", Message: "required"}
	}
	return nil
}

func Authorize(platform.Identity, Input) error { return nil }

func Ask(ctx context.Context, services app.Services, input Input) (Output, error) {
	if services.BlobGateway == nil {
		return Output{}, platform.ErrUnavailable
	}

	objectKey := "files/" + input.FileID
	url, err := services.BlobGateway.PresignUpload(ctx, input.Tenant, objectKey, input.ContentType)
	if err != nil {
		return Output{}, err
	}

	return Output{UploadURL: url, ObjectKey: objectKey}, nil
}
