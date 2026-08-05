package msgraph

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestHonorRetryAfter_NoAPIError(t *testing.T) {
	sentinel := errors.New("boom")
	start := time.Now()
	got := HonorRetryAfter(context.Background(), sentinel)
	if elapsed := time.Since(start); elapsed > 20*time.Millisecond {
		t.Fatalf("expected immediate return for non-APIError, slept %v", elapsed)
	}
	if !errors.Is(got, sentinel) {
		t.Fatalf("expected the original error back, got %v", got)
	}
}

func TestHonorRetryAfter_ZeroRetryAfter(t *testing.T) {
	ae := &APIError{RetryAfter: 0}
	start := time.Now()
	got := HonorRetryAfter(context.Background(), ae)
	if elapsed := time.Since(start); elapsed > 20*time.Millisecond {
		t.Fatalf("expected immediate return for RetryAfter=0, slept %v", elapsed)
	}
	if !errors.Is(got, ae) {
		t.Fatalf("expected the original error back, got %v", got)
	}
}

func TestHonorRetryAfter_SleepsForRetryAfter(t *testing.T) {
	ae := &APIError{RetryAfter: 40 * time.Millisecond}
	start := time.Now()
	got := HonorRetryAfter(context.Background(), ae)
	if elapsed := time.Since(start); elapsed < 40*time.Millisecond {
		t.Fatalf("expected to block >= 40ms, only slept %v", elapsed)
	}
	if !errors.Is(got, ae) {
		t.Fatalf("expected the original error back, got %v", got)
	}
}

func TestHonorRetryAfter_CtxCancelPreemptsSleep(t *testing.T) {
	ae := &APIError{RetryAfter: 5 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled
	start := time.Now()
	got := HonorRetryAfter(ctx, ae)
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("expected ctx cancellation to preempt the 5s sleep, slept %v", elapsed)
	}
	if !errors.Is(got, ae) {
		t.Fatalf("expected the original error back, got %v", got)
	}
}

// A wrapped *APIError must still trigger the sleep path via errors.As —
// pins the unwrapping behavior a naive type-assertion refactor could break.
func TestHonorRetryAfter_WrappedAPIError(t *testing.T) {
	ae := &APIError{RetryAfter: 40 * time.Millisecond}
	wrapped := fmt.Errorf("refresh failed: %w", ae)
	start := time.Now()
	got := HonorRetryAfter(context.Background(), wrapped)
	if elapsed := time.Since(start); elapsed < 40*time.Millisecond {
		t.Fatalf("expected wrapped APIError to trigger the sleep, only slept %v", elapsed)
	}
	if !errors.Is(got, wrapped) {
		t.Fatalf("expected the wrapped error back, got %v", got)
	}
}
