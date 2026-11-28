package store_test

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"testing"
	"time"

	"downstream/internal/store"
)

// sessionSecretForm is the form of the session secret: "64 lower-case hex
// characters (32 bytes from crypto/rand)" (login.go SessionSecret).
var sessionSecretForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

const (
	testHash  = "pbkdf2-sha256$600000$c2FsdA$aGFzaA"
	testHash2 = "pbkdf2-sha256$600000$b3RoZXI$aGFzaDI"
)

func pwLogin(user, hash string) store.LoginSettings {
	return store.LoginSettings{Mode: store.LoginPassword, Username: user, PasswordHash: hash}
}

func mustLogin(t *testing.T, st *store.Store) store.LoginSettings {
	t.Helper()
	l, err := st.Login(t.Context())
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	return l
}

func mustSetLogin(t *testing.T, st *store.Store, l store.LoginSettings) {
	t.Helper()
	if err := st.SetLogin(t.Context(), l); err != nil {
		t.Fatalf("SetLogin(%+v): %v", l, err)
	}
}

func mustSessionSecret(t *testing.T, st *store.Store) string {
	t.Helper()
	s, err := st.SessionSecret(t.Context())
	if err != nil {
		t.Fatalf("SessionSecret: %v", err)
	}
	return s
}

func checkSecretForm(t *testing.T, what, secret string) {
	t.Helper()
	if !sessionSecretForm.MatchString(secret) {
		t.Errorf("%s = %q, want 64 lower-case hex characters", what, secret)
	}
}

// checkLogin fails the test unless the stored login is want.
func checkLogin(t *testing.T, st *store.Store, want store.LoginSettings) {
	t.Helper()
	if got := mustLogin(t, st); got != want {
		t.Errorf("Login = %+v, want %+v", got, want)
	}
}

// login.go Login: "Nothing stored: LoginSettings{} (Mode LoginUnset) and no error."
func TestLoginEmptyStore(t *testing.T) {
	st := openTestStore(t)
	got, err := st.Login(t.Context())
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if got != (store.LoginSettings{}) {
		t.Errorf("Login = %+v, want LoginSettings{}", got)
	}
	if got.Mode != store.LoginUnset {
		t.Errorf("Mode = %q, want LoginUnset", got.Mode)
	}
}

// login.go SetLogin: "Mode must be LoginPassword (with a non-empty Username
// and PasswordHash) or LoginOff (Username and PasswordHash are dropped)".
func TestSetLoginRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		in   store.LoginSettings
		want store.LoginSettings
	}{
		{"password keeps user name and hash",
			pwLogin("alice", testHash), pwLogin("alice", testHash)},
		{"password keeps a user name with spaces and case as given",
			pwLogin(" Alice B ", testHash), pwLogin(" Alice B ", testHash)},
		{"password keeps a non-ASCII user name",
			pwLogin("Jürgen", testHash), pwLogin("Jürgen", testHash)},
		{"off with nothing else",
			store.LoginSettings{Mode: store.LoginOff}, store.LoginSettings{Mode: store.LoginOff}},
		// login.go: "(Username and PasswordHash are dropped)"
		{"off drops a given user name and hash",
			store.LoginSettings{Mode: store.LoginOff, Username: "alice", PasswordHash: testHash},
			store.LoginSettings{Mode: store.LoginOff}},
		{"off drops a given hash alone",
			store.LoginSettings{Mode: store.LoginOff, PasswordHash: testHash},
			store.LoginSettings{Mode: store.LoginOff}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			mustSetLogin(t, st, tt.in)
			checkLogin(t, st, tt.want)
		})
	}

	t.Run("a later SetLogin replaces the earlier one", func(t *testing.T) {
		st := openTestStore(t)
		mustSetLogin(t, st, pwLogin("alice", testHash))
		mustSetLogin(t, st, pwLogin("bob", testHash2))
		checkLogin(t, st, pwLogin("bob", testHash2))
	})

	t.Run("password to off drops user name and hash", func(t *testing.T) {
		st := openTestStore(t)
		mustSetLogin(t, st, pwLogin("alice", testHash))
		mustSetLogin(t, st, store.LoginSettings{Mode: store.LoginOff})
		checkLogin(t, st, store.LoginSettings{Mode: store.LoginOff})
	})

	t.Run("off to password stores the new user", func(t *testing.T) {
		st := openTestStore(t)
		mustSetLogin(t, st, store.LoginSettings{Mode: store.LoginOff})
		mustSetLogin(t, st, pwLogin("alice", testHash))
		checkLogin(t, st, pwLogin("alice", testHash))
	})

	// login.go keyLogin: stored in the settings table, so it outlives the process.
	t.Run("survives closing and reopening the store", func(t *testing.T) {
		path := t.TempDir() + "/login.db"
		st := openUnmanaged(t, path)
		mustSetLogin(t, st, pwLogin("alice", testHash))
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		st = openUnmanaged(t, path)
		defer func() { _ = st.Close() }()
		checkLogin(t, st, pwLogin("alice", testHash))
	})
}

// login.go SetLogin: "anything else is an error". An error stores nothing.
func TestSetLoginInvalid(t *testing.T) {
	tests := []struct {
		name string
		in   store.LoginSettings
	}{
		{"unknown mode", store.LoginSettings{Mode: "admin", Username: "alice", PasswordHash: testHash}},
		{"apikey is not a stored mode", store.LoginSettings{Mode: "apikey"}},
		{"setup is not a stored mode", store.LoginSettings{Mode: "setup"}},
		{"mode in upper case is unknown", store.LoginSettings{Mode: "PASSWORD", Username: "alice", PasswordHash: testHash}},
		{"LoginUnset", store.LoginSettings{Mode: store.LoginUnset}},
		{"LoginUnset with user name and hash", store.LoginSettings{Mode: store.LoginUnset, Username: "alice", PasswordHash: testHash}},
		{"password without user name", pwLogin("", testHash)},
		{"password without hash", pwLogin("alice", "")},
		{"password with neither", pwLogin("", "")},
	}
	for _, tt := range tests {
		t.Run(tt.name+" on an empty store", func(t *testing.T) {
			st := openTestStore(t)
			if err := st.SetLogin(t.Context(), tt.in); err == nil {
				t.Fatalf("SetLogin(%+v): no error", tt.in)
			}
			checkLogin(t, st, store.LoginSettings{})
		})
		t.Run(tt.name+" keeps the stored login", func(t *testing.T) {
			st := openTestStore(t)
			mustSetLogin(t, st, pwLogin("alice", testHash))
			if err := st.SetLogin(t.Context(), tt.in); err == nil {
				t.Fatalf("SetLogin(%+v): no error", tt.in)
			}
			checkLogin(t, st, pwLogin("alice", testHash))
		})
	}
}

// login.go SessionSecret: "64 lower-case hex characters ... The first call
// creates it; concurrent first calls return the same secret (as SabnzbdKey)."
func TestSessionSecret(t *testing.T) {
	t.Run("first call creates a secret of the documented form", func(t *testing.T) {
		st := openTestStore(t)
		checkSecretForm(t, "SessionSecret", mustSessionSecret(t, st))
	})

	t.Run("repeated calls return the same secret", func(t *testing.T) {
		st := openTestStore(t)
		first := mustSessionSecret(t, st)
		for i := range 3 {
			if got := mustSessionSecret(t, st); got != first {
				t.Fatalf("call %d: SessionSecret = %q, want %q", i+2, got, first)
			}
		}
	})

	t.Run("two fresh stores get different secrets", func(t *testing.T) {
		a, b := mustSessionSecret(t, openTestStore(t)), mustSessionSecret(t, openTestStore(t))
		if a == b {
			t.Errorf("two fresh stores both returned %q", a)
		}
	})

	t.Run("reading the secret does not store a login", func(t *testing.T) {
		st := openTestStore(t)
		mustSessionSecret(t, st)
		checkLogin(t, st, store.LoginSettings{})
	})

	t.Run("the secret is not the SABnzbd key", func(t *testing.T) {
		st := openTestStore(t)
		if s, k := mustSessionSecret(t, st), mustSabnzbdKey(t, st); s == k {
			t.Errorf("session secret equals the SABnzbd key %q", k)
		}
	})

	t.Run("survives closing and reopening the store", func(t *testing.T) {
		path := t.TempDir() + "/secret.db"
		st := openUnmanaged(t, path)
		first := mustSessionSecret(t, st)
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		st = openUnmanaged(t, path)
		defer func() { _ = st.Close() }()
		if got := mustSessionSecret(t, st); got != first {
			t.Errorf("SessionSecret after reopen = %q, want %q", got, first)
		}
	})

	t.Run("concurrent first calls all get the same secret", func(t *testing.T) {
		const callers = 12
		st := openTestStore(t)
		secrets := make([]string, callers)
		errs := make([]error, callers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range callers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				secrets[i], errs[i] = st.SessionSecret(t.Context())
			}()
		}
		close(start)
		wg.Wait()
		for i := range callers {
			if errs[i] != nil {
				t.Fatalf("caller %d: SessionSecret: %v", i, errs[i])
			}
			if secrets[i] != secrets[0] {
				t.Errorf("caller %d got %q, caller 0 got %q", i, secrets[i], secrets[0])
			}
		}
		checkSecretForm(t, "secret", secrets[0])
		if got := mustSessionSecret(t, st); got != secrets[0] {
			t.Errorf("SessionSecret afterwards = %q, want %q", got, secrets[0])
		}
	})
}

// login.go SetLogin: "replaces the session secret with a new random one in
// the same transaction, so every session minted under the old secret ends."
func TestSetLoginReplacesSessionSecret(t *testing.T) {
	inputs := []struct {
		name string
		in   store.LoginSettings
	}{
		{"password", pwLogin("alice", testHash)},
		{"off", store.LoginSettings{Mode: store.LoginOff}},
	}
	for _, tt := range inputs {
		t.Run(tt.name+" replaces an existing secret", func(t *testing.T) {
			st := openTestStore(t)
			before := mustSessionSecret(t, st)
			mustSetLogin(t, st, tt.in)
			after := mustSessionSecret(t, st)
			checkSecretForm(t, "SessionSecret after SetLogin", after)
			if after == before {
				t.Errorf("SessionSecret unchanged by SetLogin: %q", after)
			}
			if again := mustSessionSecret(t, st); again != after {
				t.Errorf("SessionSecret = %q on the second read, want the stable %q", again, after)
			}
		})
		t.Run(tt.name+" works when no secret was created yet", func(t *testing.T) {
			st := openTestStore(t)
			mustSetLogin(t, st, tt.in)
			checkSecretForm(t, "SessionSecret", mustSessionSecret(t, st))
		})
	}

	t.Run("every SetLogin gives a new secret", func(t *testing.T) {
		st := openTestStore(t)
		seen := map[string]bool{mustSessionSecret(t, st): true}
		for _, in := range []store.LoginSettings{
			pwLogin("alice", testHash),
			pwLogin("alice", testHash), // same input again still ends sessions
			{Mode: store.LoginOff},
			pwLogin("bob", testHash2),
		} {
			mustSetLogin(t, st, in)
			s := mustSessionSecret(t, st)
			if seen[s] {
				t.Fatalf("SessionSecret %q was already used by an earlier login", s)
			}
			seen[s] = true
		}
	})

	t.Run("the new secret survives closing and reopening the store", func(t *testing.T) {
		path := t.TempDir() + "/rotate.db"
		st := openUnmanaged(t, path)
		old := mustSessionSecret(t, st)
		mustSetLogin(t, st, pwLogin("alice", testHash))
		fresh := mustSessionSecret(t, st)
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		st = openUnmanaged(t, path)
		defer func() { _ = st.Close() }()
		if got := mustSessionSecret(t, st); got != fresh || got == old {
			t.Errorf("SessionSecret after reopen = %q, want %q (old was %q)", got, fresh, old)
		}
	})

	// login.go SetLogin: an error stores nothing, so sessions stay valid.
	t.Run("a failed SetLogin keeps the secret", func(t *testing.T) {
		invalid := []store.LoginSettings{
			{Mode: "admin"},
			{Mode: store.LoginUnset},
			pwLogin("", testHash),
			pwLogin("alice", ""),
		}
		st := openTestStore(t)
		mustSetLogin(t, st, pwLogin("alice", testHash))
		before := mustSessionSecret(t, st)
		for _, in := range invalid {
			if err := st.SetLogin(t.Context(), in); err == nil {
				t.Fatalf("SetLogin(%+v): no error", in)
			}
			if got := mustSessionSecret(t, st); got != before {
				t.Errorf("SessionSecret after failed SetLogin(%+v) = %q, want %q", in, got, before)
			}
		}
	})

	t.Run("a failed SetLogin on a fresh store keeps the secret", func(t *testing.T) {
		st := openTestStore(t)
		before := mustSessionSecret(t, st)
		if err := st.SetLogin(t.Context(), pwLogin("alice", "")); err == nil {
			t.Fatal("SetLogin without hash: no error")
		}
		if got := mustSessionSecret(t, st); got != before {
			t.Errorf("SessionSecret = %q, want %q", got, before)
		}
	})
}

// addTestServer creates one server, which closes the first-run window.
func addTestServer(t *testing.T, st *store.Store) store.Server {
	t.Helper()
	srv, err := st.CreateServer(t.Context(), baseServerInput())
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	return srv
}

// login.go SetupLogin: "stores l like SetLogin, but only while no login is
// stored and no server exists (the first-run setup)".
func TestSetupLogin(t *testing.T) {
	inputs := []struct {
		name string
		in   store.LoginSettings
		want store.LoginSettings
	}{
		{"password", pwLogin("alice", testHash), pwLogin("alice", testHash)},
		{"off", store.LoginSettings{Mode: store.LoginOff}, store.LoginSettings{Mode: store.LoginOff}},
		{"off drops a given user name and hash",
			store.LoginSettings{Mode: store.LoginOff, Username: "alice", PasswordHash: testHash},
			store.LoginSettings{Mode: store.LoginOff}},
	}
	for _, tt := range inputs {
		t.Run(tt.name+" on an empty store succeeds", func(t *testing.T) {
			st := openTestStore(t)
			if err := st.SetupLogin(t.Context(), tt.in); err != nil {
				t.Fatalf("SetupLogin: %v", err)
			}
			checkLogin(t, st, tt.want)
			checkSecretForm(t, "SessionSecret", mustSessionSecret(t, st))
		})
		t.Run(tt.name+" stores a new session secret", func(t *testing.T) {
			st := openTestStore(t)
			before := mustSessionSecret(t, st)
			if err := st.SetupLogin(t.Context(), tt.in); err != nil {
				t.Fatalf("SetupLogin: %v", err)
			}
			after := mustSessionSecret(t, st)
			checkSecretForm(t, "SessionSecret after SetupLogin", after)
			if after == before {
				t.Errorf("SessionSecret unchanged by SetupLogin: %q", after)
			}
		})
	}

	t.Run("survives closing and reopening the store", func(t *testing.T) {
		path := t.TempDir() + "/setup.db"
		st := openUnmanaged(t, path)
		if err := st.SetupLogin(t.Context(), pwLogin("alice", testHash)); err != nil {
			t.Fatalf("SetupLogin: %v", err)
		}
		secret := mustSessionSecret(t, st)
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		st = openUnmanaged(t, path)
		defer func() { _ = st.Close() }()
		checkLogin(t, st, pwLogin("alice", testHash))
		if got := mustSessionSecret(t, st); got != secret {
			t.Errorf("SessionSecret after reopen = %q, want %q", got, secret)
		}
	})

	// login.go SetupLogin: "stores l like SetLogin", so invalid input is an
	// error on an open window too, and it does not close the window.
	t.Run("invalid input is an error, not a conflict, and stores nothing", func(t *testing.T) {
		invalid := []store.LoginSettings{
			{Mode: "admin"},
			{Mode: store.LoginUnset},
			pwLogin("", testHash),
			pwLogin("alice", ""),
		}
		st := openTestStore(t)
		secret := mustSessionSecret(t, st)
		for _, in := range invalid {
			err := st.SetupLogin(t.Context(), in)
			if err == nil {
				t.Fatalf("SetupLogin(%+v): no error", in)
			}
			if errors.Is(err, store.ErrConflict) {
				t.Errorf("SetupLogin(%+v): error = %v, want a validation error, not ErrConflict", in, err)
			}
		}
		checkLogin(t, st, store.LoginSettings{})
		if got := mustSessionSecret(t, st); got != secret {
			t.Errorf("SessionSecret = %q after failed setups, want %q", got, secret)
		}
		if err := st.SetupLogin(t.Context(), pwLogin("alice", testHash)); err != nil {
			t.Errorf("SetupLogin after the failed calls: %v", err)
		}
	})
}

// login.go SetupLogin: "otherwise it changes nothing and returns ErrConflict".
func TestSetupLoginConflict(t *testing.T) {
	setups := []struct {
		name  string
		setup func(t *testing.T, st *store.Store)
		want  store.LoginSettings // the login that must survive
	}{
		{"a password login is stored",
			func(t *testing.T, st *store.Store) { mustSetLogin(t, st, pwLogin("alice", testHash)) },
			pwLogin("alice", testHash)},
		{"login off is stored",
			func(t *testing.T, st *store.Store) { mustSetLogin(t, st, store.LoginSettings{Mode: store.LoginOff}) },
			store.LoginSettings{Mode: store.LoginOff}},
		{"a server exists",
			func(t *testing.T, st *store.Store) { addTestServer(t, st) },
			store.LoginSettings{}},
		{"a server exists and a password login is stored",
			func(t *testing.T, st *store.Store) {
				addTestServer(t, st)
				mustSetLogin(t, st, pwLogin("alice", testHash))
			},
			pwLogin("alice", testHash)},
		{"an earlier setup succeeded",
			func(t *testing.T, st *store.Store) {
				if err := st.SetupLogin(t.Context(), pwLogin("alice", testHash)); err != nil {
					t.Fatalf("first SetupLogin: %v", err)
				}
			},
			pwLogin("alice", testHash)},
		// login.go SetupOpen: the install must be empty: no server, no indexer, no job.
		{"only an indexer exists",
			func(t *testing.T, st *store.Store) { addTestIndexer(t, st) },
			store.LoginSettings{}},
		{"only a queued job exists",
			func(t *testing.T, st *store.Store) { createJob(t, st, "queued") },
			store.LoginSettings{}},
		{"only a finished job exists in the history",
			func(t *testing.T, st *store.Store) {
				createFinished(t, st, finishSpec{name: "done", at: baseTime})
			},
			store.LoginSettings{}},
		{"the only server was deleted but an indexer is left",
			func(t *testing.T, st *store.Store) {
				srv := addTestServer(t, st)
				addTestIndexer(t, st)
				deleteTestServer(t, st, srv.ID)
			},
			store.LoginSettings{}},
		{"the only server was deleted but a job is left",
			func(t *testing.T, st *store.Store) {
				srv := addTestServer(t, st)
				createJob(t, st, "queued")
				deleteTestServer(t, st, srv.ID)
			},
			store.LoginSettings{}},
		{"the only server was deleted but a finished job is left in the history",
			func(t *testing.T, st *store.Store) {
				srv := addTestServer(t, st)
				createFinished(t, st, finishSpec{name: "done", at: baseTime})
				deleteTestServer(t, st, srv.ID)
			},
			store.LoginSettings{}},
		{"a disabled server exists",
			func(t *testing.T, st *store.Store) {
				in := baseServerInput()
				in.Enabled = false
				if _, err := st.CreateServer(t.Context(), in); err != nil {
					t.Fatalf("CreateServer: %v", err)
				}
			},
			store.LoginSettings{}},
		// api.md "Login": the install is not empty with a search, an extra
		// category or any stored setting but the session secret.
		{"only a search was made",
			func(t *testing.T, st *store.Store) { addTestSearch(t, st) },
			store.LoginSettings{}},
		{"only a category besides Default exists",
			func(t *testing.T, st *store.Store) { addTestCategory(t, st) },
			store.LoginSettings{}},
		{"only the speed limit is stored",
			func(t *testing.T, st *store.Store) {
				if err := st.SetSpeedLimit(t.Context(), 1_000_000); err != nil {
					t.Fatalf("SetSpeedLimit: %v", err)
				}
			},
			store.LoginSettings{}},
		{"only the paths are stored",
			func(t *testing.T, st *store.Store) {
				if err := st.SetPaths(t.Context(), store.Paths{Completed: "/srv/done"}); err != nil {
					t.Fatalf("SetPaths: %v", err)
				}
			},
			store.LoginSettings{}},
		{"only the SABnzbd key was created",
			func(t *testing.T, st *store.Store) { mustSabnzbdKey(t, st) },
			store.LoginSettings{}},
	}
	attempts := []struct {
		name string
		in   store.LoginSettings
	}{
		{"password", pwLogin("mallory", testHash2)},
		{"off", store.LoginSettings{Mode: store.LoginOff}},
	}
	for _, s := range setups {
		for _, a := range attempts {
			t.Run(s.name+", setup "+a.name, func(t *testing.T) {
				st := openTestStore(t)
				s.setup(t, st)
				secret := mustSessionSecret(t, st)

				err := st.SetupLogin(t.Context(), a.in)
				if !errors.Is(err, store.ErrConflict) {
					t.Fatalf("SetupLogin(%+v): error = %v, want ErrConflict", a.in, err)
				}
				checkLogin(t, st, s.want)
				if got := mustSessionSecret(t, st); got != secret {
					t.Errorf("SessionSecret = %q after the refused setup, want %q", got, secret)
				}
				// login.go SetupLogin: it conflicts exactly when SetupOpen is false.
				if open := mustSetupOpen(t, st); open {
					t.Errorf("SetupOpen = true although SetupLogin was refused")
				}
				// Refusing twice stays a refusal.
				if err := st.SetupLogin(t.Context(), a.in); !errors.Is(err, store.ErrConflict) {
					t.Errorf("second SetupLogin: error = %v, want ErrConflict", err)
				}
			})
		}
	}

	// login.go SetupLogin: "while no login is stored" counts login off too, and a
	// SetLogin (the logged-in path) is never refused.
	t.Run("SetLogin still works after a refused setup", func(t *testing.T) {
		st := openTestStore(t)
		addTestServer(t, st)
		if err := st.SetupLogin(t.Context(), pwLogin("mallory", testHash)); !errors.Is(err, store.ErrConflict) {
			t.Fatalf("SetupLogin: error = %v, want ErrConflict", err)
		}
		mustSetLogin(t, st, pwLogin("alice", testHash))
		checkLogin(t, st, pwLogin("alice", testHash))
	})

	// login.go SetupLogin: "Invalid input is checked first: an error that is
	// not ErrConflict", also when the window is closed.
	t.Run("invalid input on a closed window is a validation error, not a conflict", func(t *testing.T) {
		closed := []struct {
			name  string
			setup func(t *testing.T, st *store.Store)
		}{
			{"login stored", func(t *testing.T, st *store.Store) { mustSetLogin(t, st, pwLogin("alice", testHash)) }},
			{"server exists", func(t *testing.T, st *store.Store) { addTestServer(t, st) }},
			{"indexer exists", func(t *testing.T, st *store.Store) { addTestIndexer(t, st) }},
			{"job exists", func(t *testing.T, st *store.Store) { createJob(t, st, "queued") }},
		}
		invalid := []store.LoginSettings{
			{Mode: "admin"},
			{Mode: store.LoginUnset},
			pwLogin("", testHash),
			pwLogin("alice", ""),
		}
		for _, c := range closed {
			t.Run(c.name, func(t *testing.T) {
				st := openTestStore(t)
				c.setup(t, st)
				if mustSetupOpen(t, st) {
					t.Fatal("SetupOpen = true, the window should be closed in this state")
				}
				for _, in := range invalid {
					err := st.SetupLogin(t.Context(), in)
					if err == nil {
						t.Fatalf("SetupLogin(%+v): no error", in)
					}
					if errors.Is(err, store.ErrConflict) {
						t.Errorf("SetupLogin(%+v): error = %v, want a validation error, not ErrConflict", in, err)
					}
				}
			})
		}
	})
}

func mustSetupOpen(t *testing.T, st *store.Store) bool {
	t.Helper()
	open, err := st.SetupOpen(t.Context())
	if err != nil {
		t.Fatalf("SetupOpen: %v", err)
	}
	return open
}

func addTestIndexer(t *testing.T, st *store.Store) store.Indexer {
	t.Helper()
	ix, err := st.CreateIndexer(t.Context(), baseIndexerInput())
	if err != nil {
		t.Fatalf("CreateIndexer: %v", err)
	}
	return ix
}

// addTestCategory creates a category besides Default.
func addTestCategory(t *testing.T, st *store.Store) store.Category {
	t.Helper()
	return mustCategory(t, st, store.CategoryInput{Name: "Movies", Folder: "movies", PostProcess: true})
}

// addTestSearch stores one search in the history.
func addTestSearch(t *testing.T, st *store.Store) {
	t.Helper()
	if err := st.AddRecentSearch(t.Context(), "ubuntu 24.04", baseTime); err != nil {
		t.Fatalf("AddRecentSearch: %v", err)
	}
}

func deleteTestServer(t *testing.T, st *store.Store, id string) {
	t.Helper()
	if err := st.DeleteServer(t.Context(), id); err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}
}

// login.go SetupOpen and api.md "Login": true only when no login is stored
// and the install is empty: no server, no indexer, no job (queued or in the
// history), no search history, no category besides Default and no stored
// setting other than the session secret. Deleting every server of a used
// install does not reopen it.
func TestSetupOpen(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, st *store.Store)
		want  bool
	}{
		{"empty store", func(*testing.T, *store.Store) {}, true},
		{"password login stored",
			func(t *testing.T, st *store.Store) { mustSetLogin(t, st, pwLogin("alice", testHash)) }, false},
		{"login off stored",
			func(t *testing.T, st *store.Store) { mustSetLogin(t, st, store.LoginSettings{Mode: store.LoginOff}) }, false},
		{"session secret read only",
			func(t *testing.T, st *store.Store) { mustSessionSecret(t, st) }, true},
		// Changed from true: SabnzbdKey creates the setting sabnzbd_key on its
		// first read, and any stored setting but the session secret closes the
		// window (api.md "Login": "no stored setting ... SABnzbd key").
		{"SABnzbd key read (creates sabnzbd_key)",
			func(t *testing.T, st *store.Store) { mustSabnzbdKey(t, st) }, false},
		{"SABnzbd key regenerated",
			func(t *testing.T, st *store.Store) {
				if _, err := st.RegenerateSabnzbdKey(t.Context()); err != nil {
					t.Fatalf("RegenerateSabnzbdKey: %v", err)
				}
			}, false},
		{"speed limit, paths and cleanup setting read only",
			func(t *testing.T, st *store.Store) {
				if _, err := st.SpeedLimit(t.Context()); err != nil {
					t.Fatalf("SpeedLimit: %v", err)
				}
				if _, err := st.Paths(t.Context()); err != nil {
					t.Fatalf("Paths: %v", err)
				}
				if _, err := st.CleanupAfterSuccess(t.Context()); err != nil {
					t.Fatalf("CleanupAfterSuccess: %v", err)
				}
			}, true},
		{"the Default category read and listed",
			func(t *testing.T, st *store.Store) {
				if _, err := st.DefaultCategory(t.Context()); err != nil {
					t.Fatalf("DefaultCategory: %v", err)
				}
				if _, err := st.ListCategories(t.Context()); err != nil {
					t.Fatalf("ListCategories: %v", err)
				}
			}, true},
		{"session secret and SABnzbd key read",
			func(t *testing.T, st *store.Store) { mustSessionSecret(t, st); mustSabnzbdKey(t, st) }, false},
		// The settings and rows below are new: each closes the window alone.
		{"a search in the history",
			func(t *testing.T, st *store.Store) { addTestSearch(t, st) }, false},
		{"a category besides Default",
			func(t *testing.T, st *store.Store) { addTestCategory(t, st) }, false},
		{"a category besides Default, deleted again",
			func(t *testing.T, st *store.Store) {
				if err := st.DeleteCategory(t.Context(), addTestCategory(t, st).ID); err != nil {
					t.Fatalf("DeleteCategory: %v", err)
				}
			}, true},
		{"speed limit stored",
			func(t *testing.T, st *store.Store) {
				if err := st.SetSpeedLimit(t.Context(), 1_000_000); err != nil {
					t.Fatalf("SetSpeedLimit: %v", err)
				}
			}, false},
		// A stored value is a stored setting, also when it equals the default.
		{"speed limit stored as 0 (no limit)",
			func(t *testing.T, st *store.Store) {
				if err := st.SetSpeedLimit(t.Context(), 0); err != nil {
					t.Fatalf("SetSpeedLimit: %v", err)
				}
			}, false},
		{"paths stored",
			func(t *testing.T, st *store.Store) {
				if err := st.SetPaths(t.Context(), store.Paths{Incomplete: "/srv/inc", Completed: "/srv/done"}); err != nil {
					t.Fatalf("SetPaths: %v", err)
				}
			}, false},
		{"cleanup setting stored off",
			func(t *testing.T, st *store.Store) {
				if err := st.SetCleanupAfterSuccess(t.Context(), false); err != nil {
					t.Fatalf("SetCleanupAfterSuccess: %v", err)
				}
			}, false},
		{"cleanup setting stored on (the default)",
			func(t *testing.T, st *store.Store) {
				if err := st.SetCleanupAfterSuccess(t.Context(), true); err != nil {
					t.Fatalf("SetCleanupAfterSuccess: %v", err)
				}
			}, false},
		{"a server",
			func(t *testing.T, st *store.Store) { addTestServer(t, st) }, false},
		{"an indexer",
			func(t *testing.T, st *store.Store) { addTestIndexer(t, st) }, false},
		{"a queued job",
			func(t *testing.T, st *store.Store) { createJob(t, st, "queued") }, false},
		{"a completed job in the history",
			func(t *testing.T, st *store.Store) {
				createFinished(t, st, finishSpec{name: "done", at: baseTime})
			}, false},
		{"a failed job in the history",
			func(t *testing.T, st *store.Store) {
				createFinished(t, st, finishSpec{name: "bad", status: store.StateFailed, at: baseTime})
			}, false},
		{"server, indexer and job",
			func(t *testing.T, st *store.Store) {
				addTestServer(t, st)
				addTestIndexer(t, st)
				createJob(t, st, "queued")
			}, false},
		{"login stored and a server",
			func(t *testing.T, st *store.Store) {
				addTestServer(t, st)
				mustSetLogin(t, st, pwLogin("alice", testHash))
			}, false},
		{"the only server deleted again",
			func(t *testing.T, st *store.Store) { deleteTestServer(t, st, addTestServer(t, st).ID) }, true},
		{"the only indexer deleted again",
			func(t *testing.T, st *store.Store) {
				ix := addTestIndexer(t, st)
				if err := st.DeleteIndexer(t.Context(), ix.ID); err != nil {
					t.Fatalf("DeleteIndexer: %v", err)
				}
			}, true},
		{"the only queued job deleted again",
			func(t *testing.T, st *store.Store) {
				if err := st.DeleteJob(t.Context(), createJob(t, st, "queued").ID); err != nil {
					t.Fatalf("DeleteJob: %v", err)
				}
			}, true},
		{"the only finished job deleted with its history",
			func(t *testing.T, st *store.Store) {
				j := createFinished(t, st, finishSpec{name: "done", at: baseTime})
				if err := st.DeleteJob(t.Context(), j.ID); err != nil {
					t.Fatalf("DeleteJob: %v", err)
				}
			}, true},
		{"server deleted, nothing else left",
			func(t *testing.T, st *store.Store) {
				srv := addTestServer(t, st)
				ix := addTestIndexer(t, st)
				deleteTestServer(t, st, srv.ID)
				if err := st.DeleteIndexer(t.Context(), ix.ID); err != nil {
					t.Fatalf("DeleteIndexer: %v", err)
				}
			}, true},
		{"server deleted, an indexer left",
			func(t *testing.T, st *store.Store) {
				srv := addTestServer(t, st)
				addTestIndexer(t, st)
				deleteTestServer(t, st, srv.ID)
			}, false},
		{"server deleted, a queued job left",
			func(t *testing.T, st *store.Store) {
				srv := addTestServer(t, st)
				createJob(t, st, "queued")
				deleteTestServer(t, st, srv.ID)
			}, false},
		{"server deleted, a finished job left in the history",
			func(t *testing.T, st *store.Store) {
				srv := addTestServer(t, st)
				createFinished(t, st, finishSpec{name: "done", at: baseTime})
				deleteTestServer(t, st, srv.ID)
			}, false},
		{"server deleted after a login was stored",
			func(t *testing.T, st *store.Store) {
				srv := addTestServer(t, st)
				mustSetLogin(t, st, pwLogin("alice", testHash))
				deleteTestServer(t, st, srv.ID)
			}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			tt.setup(t, st)
			if got := mustSetupOpen(t, st); got != tt.want {
				t.Errorf("SetupOpen = %v, want %v", got, tt.want)
			}
			// login.go SetupLogin: "conflicts exactly when SetupOpen is false".
			err := st.SetupLogin(t.Context(), pwLogin("alice", testHash))
			if tt.want && err != nil {
				t.Errorf("SetupLogin with an open window: %v", err)
			}
			if !tt.want && !errors.Is(err, store.ErrConflict) {
				t.Errorf("SetupLogin with a closed window: error = %v, want ErrConflict", err)
			}
		})
	}

	t.Run("the window is closed after a successful setup", func(t *testing.T) {
		st := openTestStore(t)
		if err := st.SetupLogin(t.Context(), pwLogin("alice", testHash)); err != nil {
			t.Fatalf("SetupLogin: %v", err)
		}
		if mustSetupOpen(t, st) {
			t.Error("SetupOpen = true after a successful setup")
		}
	})

	t.Run("the answer survives closing and reopening the store", func(t *testing.T) {
		path := t.TempDir() + "/open.db"
		st := openUnmanaged(t, path)
		srv := addTestServer(t, st)
		createJob(t, st, "queued")
		deleteTestServer(t, st, srv.ID)
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		st = openUnmanaged(t, path)
		defer func() { _ = st.Close() }()
		if mustSetupOpen(t, st) {
			t.Error("SetupOpen = true after reopen, want false (a job is left)")
		}
	})
}

// The stored settings and rows survive a restart: a used install stays
// closed.
func TestSetupOpenClosedStateSurvivesReopen(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, st *store.Store)
	}{
		{"SABnzbd key", func(t *testing.T, st *store.Store) { mustSabnzbdKey(t, st) }},
		{"search history", func(t *testing.T, st *store.Store) { addTestSearch(t, st) }},
		{"extra category", func(t *testing.T, st *store.Store) { addTestCategory(t, st) }},
		{"speed limit", func(t *testing.T, st *store.Store) {
			if err := st.SetSpeedLimit(t.Context(), 500); err != nil {
				t.Fatalf("SetSpeedLimit: %v", err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := t.TempDir() + "/closed.db"
			st := openUnmanaged(t, path)
			tt.setup(t, st)
			if err := st.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			st = openUnmanaged(t, path)
			defer func() { _ = st.Close() }()
			if mustSetupOpen(t, st) {
				t.Error("SetupOpen = true after reopen, want false")
			}
		})
	}

	// Only the session secret is stored: still open after a restart.
	t.Run("only the session secret stays open", func(t *testing.T) {
		path := t.TempDir() + "/secret.db"
		st := openUnmanaged(t, path)
		mustSessionSecret(t, st)
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		st = openUnmanaged(t, path)
		defer func() { _ = st.Close() }()
		if !mustSetupOpen(t, st) {
			t.Error("SetupOpen = false after reopen with only the session secret, want true")
		}
	})
}

// docs/ui-integration.md "M8": "The check ... runs ... before any password
// is hashed" and SetupOpen is asked on every GET /api/auth of a fresh
// install, so it must not take SQLite's write lock: it answers while
// another connection holds an open write transaction. (The store opens
// with _txlock=immediate, so a read through inTx would wait for it.)
func TestSetupOpenDoesNotTakeWriteLock(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, st *store.Store)
		want  bool
	}{
		{"open", func(*testing.T, *store.Store) {}, true},
		{"closed by a server", func(t *testing.T, st *store.Store) { addTestServer(t, st) }, false},
		{"closed by a stored login", func(t *testing.T, st *store.Store) { mustSetLogin(t, st, pwLogin("alice", testHash)) }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			tt.setup(t, st)

			// Hold the write lock on a second connection.
			conn, err := openRaw(t, path).Conn(t.Context())
			if err != nil {
				t.Fatalf("raw conn: %v", err)
			}
			defer func() { _ = conn.Close() }()
			if _, err := conn.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
				t.Fatalf("BEGIN IMMEDIATE: %v", err)
			}
			released := false
			release := func() {
				if released {
					return
				}
				released = true
				if _, err := conn.ExecContext(context.WithoutCancel(t.Context()), "ROLLBACK"); err != nil {
					t.Errorf("ROLLBACK: %v", err)
				}
			}
			defer release()

			type result struct {
				open bool
				err  error
			}
			done := make(chan result, 1)
			go func() {
				open, err := st.SetupOpen(t.Context())
				done <- result{open, err}
			}()
			select {
			case r := <-done:
				if r.err != nil {
					t.Fatalf("SetupOpen while another connection holds the write lock: %v", r.err)
				}
				if r.open != tt.want {
					t.Errorf("SetupOpen = %v, want %v", r.open, tt.want)
				}
			case <-time.After(2 * time.Second):
				t.Error("SetupOpen blocked for 2s while another connection holds a write transaction: it takes the write lock")
				release() // let the blocked call finish before the cleanup closes the store
				<-done
			}
		})
	}
}

// login.go SetupLogin: "The check and the write are one transaction, so of
// two concurrent calls only one succeeds."
func TestSetupLoginConcurrent(t *testing.T) {
	for _, callers := range []int{2, 8} {
		t.Run(string(rune('0'+callers))+" callers", func(t *testing.T) {
			st := openTestStore(t)
			users := make([]string, callers)
			errs := make([]error, callers)
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i := range callers {
				users[i] = "user" + string(rune('a'+i))
				wg.Add(1)
				go func(ctx context.Context) {
					defer wg.Done()
					<-start
					errs[i] = st.SetupLogin(ctx, pwLogin(users[i], testHash))
				}(t.Context())
			}
			close(start)
			wg.Wait()

			winner := -1
			for i, err := range errs {
				switch {
				case err == nil:
					if winner != -1 {
						t.Errorf("callers %d and %d both succeeded", winner, i)
					}
					winner = i
				case !errors.Is(err, store.ErrConflict):
					t.Errorf("caller %d: error = %v, want nil or ErrConflict", i, err)
				}
			}
			if winner == -1 {
				t.Fatal("no caller succeeded")
			}
			checkLogin(t, st, pwLogin(users[winner], testHash))
			checkSecretForm(t, "SessionSecret", mustSessionSecret(t, st))
		})
	}
}
