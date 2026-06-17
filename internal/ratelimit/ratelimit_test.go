package ratelimit_test

import (
	"context"
	"testing"
	"time"

	"github.com/asomensari/nr-tf-scanner/internal/ratelimit"
)

func TestNew_ZeroRPS(t *testing.T) {
	// Zero / negative rps should not panic; treated as 1.
	l := ratelimit.New(0)
	if l == nil {
		t.Fatal("New(0) returned nil")
	}
}

func TestWait_ImmediateOnFirstCall(t *testing.T) {
	l := ratelimit.New(10)
	ctx := context.Background()

	start := time.Now()
	if err := l.Wait(ctx); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The bucket starts full, so the first Wait should return almost immediately.
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Errorf("first Wait took %v, want < 50ms", elapsed)
	}
}

func TestWait_ContextCancellation(t *testing.T) {
	// Use rps=1 and drain the bucket, then cancel the context while waiting.
	l := ratelimit.New(1)
	ctx, cancel := context.WithCancel(context.Background())

	// Drain the single token.
	if err := l.Wait(ctx); err != nil {
		t.Fatalf("drain: unexpected error: %v", err)
	}

	// Cancel immediately before the next Wait.
	cancel()
	if err := l.Wait(ctx); err == nil {
		t.Error("Wait with cancelled context returned nil error, want non-nil")
	}
}

func TestWait_ThrottlesRequests(t *testing.T) {
	const rps = 20
	l := ratelimit.New(rps)
	ctx := context.Background()

	// Drain the initial burst (rps tokens).
	for i := 0; i < rps; i++ {
		if err := l.Wait(ctx); err != nil {
			t.Fatalf("burst drain [%d]: %v", i, err)
		}
	}

	// The next call should block for ~1/rps seconds.
	start := time.Now()
	if err := l.Wait(ctx); err != nil {
		t.Fatalf("post-burst Wait: %v", err)
	}
	elapsed := time.Since(start)

	minExpected := time.Second / rps / 2 // generous lower bound
	if elapsed < minExpected {
		t.Errorf("Wait returned in %v; expected at least %v (throttling not working)", elapsed, minExpected)
	}
}
