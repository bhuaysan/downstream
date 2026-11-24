package store_test

import (
	"testing"

	"downstream/internal/store"
)

// settings.go CleanupAfterSuccess: "It is true when never set."
func TestCleanupAfterSuccessDefaultsToTrue(t *testing.T) {
	st := openTestStore(t)
	got, err := st.CleanupAfterSuccess(t.Context())
	if err != nil {
		t.Fatalf("CleanupAfterSuccess on a new database: %v", err)
	}
	if !got {
		t.Error("default CleanupAfterSuccess = false, want true")
	}
}

func TestCleanupAfterSuccessRoundTrip(t *testing.T) {
	steps := []bool{false, true, false, false, true}
	st := openTestStore(t)
	for i, want := range steps {
		if err := st.SetCleanupAfterSuccess(t.Context(), want); err != nil {
			t.Fatalf("step %d: SetCleanupAfterSuccess(%v): %v", i, want, err)
		}
		got, err := st.CleanupAfterSuccess(t.Context())
		if err != nil {
			t.Fatalf("step %d: CleanupAfterSuccess: %v", i, err)
		}
		if got != want {
			t.Errorf("step %d: CleanupAfterSuccess = %v, want %v", i, got, want)
		}
	}
}

// The value survives closing and reopening the database, and an explicit
// false is not mistaken for "never set".
func TestCleanupAfterSuccessPersists(t *testing.T) {
	st, path := openTestStorePath(t)
	if err := st.SetCleanupAfterSuccess(t.Context(), false); err != nil {
		t.Fatalf("SetCleanupAfterSuccess(false): %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened := openUnmanaged(t, path)
	t.Cleanup(func() { _ = reopened.Close() })
	got, err := reopened.CleanupAfterSuccess(t.Context())
	if err != nil || got {
		t.Errorf("CleanupAfterSuccess after reopening = %v, %v; want false, nil", got, err)
	}
}

// The cleanup flag, the speed limit and the paths are independent settings.
func TestCleanupAfterSuccessIsIndependentOfOtherSettings(t *testing.T) {
	st := openTestStore(t)
	paths := store.Paths{Incomplete: "/i", Completed: "/c", Watch: "/w"}

	if err := st.SetSpeedLimit(t.Context(), 42); err != nil {
		t.Fatalf("SetSpeedLimit: %v", err)
	}
	if err := st.SetPaths(t.Context(), paths); err != nil {
		t.Fatalf("SetPaths: %v", err)
	}
	// Setting other values leaves the default alone.
	if got, err := st.CleanupAfterSuccess(t.Context()); err != nil || !got {
		t.Errorf("CleanupAfterSuccess after SetSpeedLimit and SetPaths = %v, %v; want true, nil", got, err)
	}

	if err := st.SetCleanupAfterSuccess(t.Context(), false); err != nil {
		t.Fatalf("SetCleanupAfterSuccess: %v", err)
	}
	if got, err := st.SpeedLimit(t.Context()); err != nil || got != 42 {
		t.Errorf("SpeedLimit = %d, %v; want 42 (unchanged)", got, err)
	}
	if got, err := st.Paths(t.Context()); err != nil || got != paths {
		t.Errorf("Paths = %+v, %v; want %+v (unchanged)", got, err, paths)
	}

	// And the other way round.
	if err := st.SetSpeedLimit(t.Context(), 0); err != nil {
		t.Fatalf("SetSpeedLimit(0): %v", err)
	}
	if err := st.SetPaths(t.Context(), store.Paths{}); err != nil {
		t.Fatalf("SetPaths: %v", err)
	}
	if got, err := st.CleanupAfterSuccess(t.Context()); err != nil || got {
		t.Errorf("CleanupAfterSuccess = %v, %v; want false (unchanged)", got, err)
	}
}
