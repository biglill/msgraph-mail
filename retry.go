package msgraph

import (
	"context"
	"errors"
	"time"
)

// HonorRetryAfter blocks for the duration requested by Microsoft Graph (via the
// Retry-After header surfaced on *APIError) before returning the underlying
// error to the caller. This back-pressures a caller's retry loop so it does not
// immediately re-hit a throttled endpoint. The sleep is preempted by ctx
// cancellation, so a shutdown during a 30-120s Retry-After window does not block.
//
// It is a single shared helper any retry loop can wrap around an error, rather
// than reimplementing the Retry-After wait at each call site. Errors that are
// not an *APIError, or carry no Retry-After, are returned immediately unchanged.
func HonorRetryAfter(ctx context.Context, err error) error {
	var ae *APIError
	if errors.As(err, &ae) && ae.RetryAfter > 0 {
		select {
		case <-time.After(ae.RetryAfter):
		case <-ctx.Done():
		}
	}
	return err
}
