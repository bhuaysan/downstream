package engine

import (
	"errors"
	"fmt"
	"testing"

	"downstream/internal/nntp"
)

// doc.go "Failover": a 502 counts toward failing a server whether it came
// from a recovery probe or ended a work session (an account that answers
// DATE but refuses every BODY). maxRefusedProbes in a row, without a
// delivery in between, refuse the account for good; a delivery or any
// other error starts the count again.
func TestRefusals(t *testing.T) {
	refused := fmt.Errorf("body: %w", nntp.ErrServiceUnavailable)
	other := errors.New("dial tcp: connection refused")
	tests := []struct {
		name string
		// steps: "502", "other" or "delivered".
		steps []string
		want  []bool // note's result per step; ignored for "delivered"
	}{
		{
			name:  "six 502 in a row",
			steps: []string{"502", "502", "502", "502", "502", "502"},
			want:  []bool{false, false, false, false, false, true},
		},
		{
			name:  "a delivery starts again",
			steps: []string{"502", "502", "502", "502", "502", "delivered", "502", "502", "502", "502", "502", "502"},
			want:  []bool{false, false, false, false, false, false, false, false, false, false, false, true},
		},
		{
			name:  "another error starts again",
			steps: []string{"502", "502", "502", "502", "502", "other", "502", "502", "502", "502", "502", "502"},
			want:  []bool{false, false, false, false, false, false, false, false, false, false, false, true},
		},
		{
			name:  "seven in a row stay refused",
			steps: []string{"502", "502", "502", "502", "502", "502", "502"},
			want:  []bool{false, false, false, false, false, true, true},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var c refusals
			for i, s := range tc.steps {
				var got bool
				switch s {
				case "delivered":
					c.reset()
					continue
				case "502":
					got = c.note(refused)
				default:
					got = c.note(other)
				}
				if got != tc.want[i] {
					t.Errorf("step %d (%s): note = %v, want %v", i, s, got, tc.want[i])
				}
			}
		})
	}
}
