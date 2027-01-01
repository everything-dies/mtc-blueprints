// Package playbackcoalescer provides the service client.
package playbackcoalescer

import "context"

type Client interface {
	SaveCheckpoint(ctx context.Context, tenant, profileID, mediaID string, positionSec, updatedMS int64) error
}
