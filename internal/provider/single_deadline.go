package provider

import "context"

type singleGenerateDeadlineKey struct{}

// WithSingleGenerateDeadline uses the caller's deadline for the response-header
// wait and suppresses automatic resubmission within one non-streaming Generate.
// Calls without a deadline and streams retain their normal transport policy.
func WithSingleGenerateDeadline(ctx context.Context) context.Context {
	return context.WithValue(ctx, singleGenerateDeadlineKey{}, true)
}

func withoutSingleGenerateDeadline(ctx context.Context) context.Context {
	if ctx.Value(singleGenerateDeadlineKey{}) != true {
		return ctx
	}
	return context.WithValue(ctx, singleGenerateDeadlineKey{}, false)
}

func singleGenerateDeadline(ctx context.Context) bool {
	if ctx.Value(singleGenerateDeadlineKey{}) != true || ctx.Value(chatStreamKey{}) == true {
		return false
	}
	_, ok := ctx.Deadline()
	return ok
}
