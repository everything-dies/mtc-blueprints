// Package locationcoalescer provides the service client.
package locationcoalescer

import "context"

type Client interface {
	RecordLocation(ctx context.Context, tenant, driverID string, lon, lat float64, updatedMS int64) error
}
