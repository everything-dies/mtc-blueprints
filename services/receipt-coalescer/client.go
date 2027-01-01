// Package receiptcoalescer provides the service client.
package receiptcoalescer

import "context"

type Client interface {
	AckReceipt(ctx context.Context, tenant, conversationID, participantID string, seq int64) error
}
