// Package blobgateway provides the service client.
package blobgateway

import "context"

type VerifiedObject struct {
	SHA256    string
	SizeBytes int64
}

type Client interface {
	PresignUpload(ctx context.Context, tenant, objectKey, contentType string) (string, error)
	VerifyObject(ctx context.Context, tenant, objectKey string) (VerifiedObject, error)
}
