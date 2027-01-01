// Package llmgateway provides the service client.
package llmgateway

import "context"

type CompletionResult struct {
	Model string
	Text  string
}

type Client interface {
	Complete(ctx context.Context, prompt string) (CompletionResult, error)
}
