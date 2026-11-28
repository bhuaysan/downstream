package api

// Parallel failed logins cannot exceed the limit (docs/api.md "Session":
// "Logins still being checked count against the 10, so parallel requests
// cannot get more than 10 guesses into a minute"). The outcome does not
// depend on scheduling: every request is either checked (and fails, so it
// is 401) or refused (429), and a request is refused exactly when 10 are
// failed or still being checked.

import (
	"io"
	"net/http"
	"sync"
	"testing"

	"downstream/internal/store"
)

const (
	// slowIterations makes one password check take a few milliseconds, so
	// the parallel requests overlap while they are checked.
	slowIterations = 50_000

	parallelLogins = 30
)

// seedSlowPassword stores a password login whose hash takes real time to
// check.
func seedSlowPassword(t *testing.T, r *authRig) {
	t.Helper()
	hash, err := hashPasswordWith(loginPass, slowIterations)
	if err != nil {
		t.Fatalf("hashPasswordWith: %v", err)
	}
	if err := r.st.SetLogin(t.Context(), store.LoginSettings{Mode: store.LoginPassword, Username: loginUser, PasswordHash: hash}); err != nil {
		t.Fatalf("store.SetLogin: %v", err)
	}
}

func TestSessionParallelFailedLoginsStopAtTen(t *testing.T) {
	tests := []struct {
		name string
		body string
		slow bool // seed a slow password hash
	}{
		{name: "wrong password with a slow hash", body: credsBody(loginUser, "wrong horse battery"), slow: true},
		{name: "wrong API key", body: loginBody("test.key.api.0002")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAuthRig(t, testKey, io.Discard)
			if tt.slow {
				seedSlowPassword(t, rig)
			} else {
				rig.seedPassword(loginUser, loginPass)
			}

			codes := make([]int, parallelLogins)
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i := range parallelLogins {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					codes[i] = postSession(rig, tt.body).Code
				}()
			}
			close(start)
			wg.Wait()

			count := map[int]int{}
			for _, c := range codes {
				count[c]++
			}
			if count[http.StatusUnauthorized] > loginMaxFailures {
				t.Errorf("%d of %d parallel wrong logins were checked (401), want at most %d",
					count[http.StatusUnauthorized], parallelLogins, loginMaxFailures)
			}
			if count[http.StatusUnauthorized]+count[http.StatusTooManyRequests] != parallelLogins {
				t.Errorf("status counts = %v, want only 401 and 429", count)
			}
			// 30 wrong logins are more than the limit, so the limit is reached
			// exactly: 10 are checked and fail, the other 20 are refused.
			if count[http.StatusUnauthorized] != loginMaxFailures {
				t.Errorf("%d requests were 401, want exactly %d (every checked request fails)",
					count[http.StatusUnauthorized], loginMaxFailures)
			}

			// The limiter is full now: even the right credentials are refused.
			wantJSONError(t, postSession(rig, loginBody(testKey)), http.StatusTooManyRequests, msgLoginTooMany)
		})
	}
}

// Successful logins in parallel never fill the limiter: each gives its slot
// back, and none of them is refused while fewer than 10 run at once.
func TestSessionParallelSuccessfulLoginsDoNotCount(t *testing.T) {
	rig := newAuthRig(t, testKey, io.Discard)
	rig.seedPassword(loginUser, loginPass)

	const parallel = 5 // below the limit: every one must be let in
	codes := make([]int, parallel)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range parallel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			codes[i] = postSession(rig, credsBody(loginUser, loginPass)).Code
		}()
	}
	close(start)
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusNoContent {
			t.Errorf("parallel login %d: status = %d, want 204", i, c)
		}
	}
	// Nothing failed, so ten wrong logins in a row are still all checked.
	for i := range loginMaxFailures {
		if rec := postSession(rig, credsBody(loginUser, "wrong horse battery")); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong login %d: status = %d, want 401", i, rec.Code)
		}
	}
	wantJSONError(t, postSession(rig, credsBody(loginUser, loginPass)), http.StatusTooManyRequests, msgLoginTooMany)
}
