package engine

import (
	"testing"
	"time"
)

// returnsWithin runs fn in a goroutine and fails the test unless it
// returns within d. A deadlocked fn leaks its goroutine but cannot hang
// the test binary.
func returnsWithin(t *testing.T, what string, d time.Duration, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s did not return within %v (deadlock?)", what, d)
	}
}
