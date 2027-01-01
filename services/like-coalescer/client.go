// Package likecoalescer provides the service client.
package likecoalescer

import "context"

type Client interface {
	RecordLike(ctx context.Context, tenant, postID string, delta int64) error
}
