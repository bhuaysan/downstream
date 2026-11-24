package store_test

import (
	"errors"
	"testing"
	"time"

	"downstream/internal/store"
)

// sameServer compares two servers, using Equal for the time.
func sameServer(a, b store.Server) bool {
	if !a.LastTestedAt.Equal(b.LastTestedAt) {
		return false
	}
	a.LastTestedAt, b.LastTestedAt = time.Time{}, time.Time{}
	return a == b
}

func baseServerInput() store.ServerInput {
	return store.ServerInput{
		Name:        "Eweka",
		Host:        "news.example.org",
		Port:        563,
		TLS:         true,
		Username:    "alice",
		Password:    ptr("hunter2"),
		Connections: 20,
		Priority:    0,
		Enabled:     true,
	}
}

func TestCreateServer(t *testing.T) {
	tests := []struct {
		name         string
		mutate       func(*store.ServerInput)
		wantPassword string
	}{
		{"all fields set", func(*store.ServerInput) {}, "hunter2"},
		// servers.go: "Password nil ... means "" on create."
		{"nil password becomes empty", func(in *store.ServerInput) { in.Password = nil }, ""},
		{"disabled without TLS", func(in *store.ServerInput) { in.TLS = false; in.Enabled = false; in.Port = 119 }, "hunter2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			in := baseServerInput()
			tt.mutate(&in)

			got, err := st.CreateServer(t.Context(), in)
			if err != nil {
				t.Fatalf("CreateServer: %v", err)
			}
			if got.ID == "" {
				t.Error("ID is empty")
			}
			want := store.Server{
				ID: got.ID, Name: in.Name, Host: in.Host, Port: in.Port, TLS: in.TLS,
				Username: in.Username, Password: tt.wantPassword, Connections: in.Connections,
				Priority: in.Priority, Enabled: in.Enabled, Status: store.ServerUntested,
			}
			if !sameServer(got, want) {
				t.Errorf("created server = %+v, want %+v", got, want)
			}
			if !got.LastTestedAt.IsZero() {
				t.Errorf("LastTestedAt = %v, want the zero time", got.LastTestedAt)
			}

			stored, err := st.Server(t.Context(), got.ID)
			if err != nil {
				t.Fatalf("Server: %v", err)
			}
			if !sameServer(stored, got) {
				t.Errorf("Server() = %+v, want %+v", stored, got)
			}
		})
	}
}

func TestCreateServerGeneratesUniqueIDs(t *testing.T) {
	st := openTestStore(t)
	seen := map[string]bool{}
	for range 20 {
		s, err := st.CreateServer(t.Context(), baseServerInput())
		if err != nil {
			t.Fatalf("CreateServer: %v", err)
		}
		if s.ID == "" || seen[s.ID] {
			t.Fatalf("id %q is empty or was handed out twice", s.ID)
		}
		seen[s.ID] = true
	}
}

// servers.go: "ListServers returns every server ordered by priority, then id."
func TestListServersOrder(t *testing.T) {
	st := openTestStore(t)

	empty, err := st.ListServers(t.Context())
	if err != nil {
		t.Fatalf("ListServers (empty): %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("ListServers on a new database = %d servers, want 0", len(empty))
	}

	priorities := []int{5, 0, 5, 1, 0, 5}
	created := make([]store.Server, len(priorities))
	for i, p := range priorities {
		in := baseServerInput()
		in.Priority = p
		s, err := st.CreateServer(t.Context(), in)
		if err != nil {
			t.Fatalf("CreateServer: %v", err)
		}
		created[i] = s
	}

	got, err := st.ListServers(t.Context())
	if err != nil {
		t.Fatalf("ListServers: %v", err)
	}
	if len(got) != len(created) {
		t.Fatalf("ListServers returned %d servers, want %d", len(got), len(created))
	}
	for i := 1; i < len(got); i++ {
		prev, cur := got[i-1], got[i]
		if prev.Priority > cur.Priority || (prev.Priority == cur.Priority && prev.ID >= cur.ID) {
			t.Errorf("servers %d and %d out of order: (prio %d, id %s) before (prio %d, id %s)",
				i-1, i, prev.Priority, prev.ID, cur.Priority, cur.ID)
		}
	}
}

func TestServerNotFound(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()
	tests := []struct {
		name string
		call func() error
	}{
		{"Server", func() error { _, err := st.Server(ctx, "nope"); return err }},
		{"UpdateServer", func() error { _, err := st.UpdateServer(ctx, "nope", baseServerInput()); return err }},
		{"DeleteServer", func() error { return st.DeleteServer(ctx, "nope") }},
		{"SetServerStatus", func() error { return st.SetServerStatus(ctx, "nope", store.ServerOK, baseTime) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("error = %v, want ErrNotFound", err)
			}
		})
	}
	if list, err := st.ListServers(ctx); err != nil || len(list) != 0 {
		t.Errorf("ListServers after failed calls = %v, %v; want no servers (nothing may be created)", list, err)
	}
}

func TestDeleteServer(t *testing.T) {
	st := openTestStore(t)
	a, err := st.CreateServer(t.Context(), baseServerInput())
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	b, err := st.CreateServer(t.Context(), baseServerInput())
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	if err := st.DeleteServer(t.Context(), a.ID); err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}
	if _, err := st.Server(t.Context(), a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Server after delete: error = %v, want ErrNotFound", err)
	}
	if err := st.DeleteServer(t.Context(), a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("second DeleteServer: error = %v, want ErrNotFound", err)
	}
	list, err := st.ListServers(t.Context())
	if err != nil {
		t.Fatalf("ListServers: %v", err)
	}
	if len(list) != 1 || list[0].ID != b.ID {
		t.Errorf("ListServers = %+v, want only server %s", list, b.ID)
	}
}

// servers.go: "DeleteServer ... Per-job usage rows for it are kept."
func TestDeleteServerKeepsJobUsage(t *testing.T) {
	st := openTestStore(t)
	srv, err := st.CreateServer(t.Context(), baseServerInput())
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	job := createJob(t, st, "usage.job")
	err = st.SaveProgress(t.Context(), store.Progress{
		Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 7, Bytes: 700}},
	})
	if err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}
	if err := st.DeleteServer(t.Context(), srv.ID); err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}
	got, err := st.JobServers(t.Context(), job.ID)
	if err != nil {
		t.Fatalf("JobServers: %v", err)
	}
	want := []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 7, Bytes: 700}}
	if len(got) != 1 || got[0] != want[0] {
		t.Errorf("JobServers after DeleteServer = %+v, want %+v", got, want)
	}
}

// servers.go: "UpdateServer ... A change to host, port, TLS, username or
// password resets the status to "untested"."
func TestUpdateServer(t *testing.T) {
	tests := []struct {
		name         string
		mutate       func(*store.ServerInput)
		wantStatus   store.ServerStatus
		wantPassword string
	}{
		{"unchanged input keeps status", func(*store.ServerInput) {}, store.ServerOK, "hunter2"},
		{"name only keeps status", func(in *store.ServerInput) { in.Name = "Renamed" }, store.ServerOK, "hunter2"},
		{"priority only keeps status", func(in *store.ServerInput) { in.Priority = 3 }, store.ServerOK, "hunter2"},
		{"connections only keeps status", func(in *store.ServerInput) { in.Connections = 5 }, store.ServerOK, "hunter2"},
		{"enabled only keeps status", func(in *store.ServerInput) { in.Enabled = false }, store.ServerOK, "hunter2"},
		{"host resets status", func(in *store.ServerInput) { in.Host = "other.example.org" }, store.ServerUntested, "hunter2"},
		{"port resets status", func(in *store.ServerInput) { in.Port = 443 }, store.ServerUntested, "hunter2"},
		{"tls resets status", func(in *store.ServerInput) { in.TLS = false }, store.ServerUntested, "hunter2"},
		{"username resets status", func(in *store.ServerInput) { in.Username = "bob" }, store.ServerUntested, "hunter2"},
		{"new password resets status", func(in *store.ServerInput) { in.Password = ptr("new-secret") }, store.ServerUntested, "new-secret"},
		{"nil password keeps the password", func(in *store.ServerInput) { in.Password = nil }, store.ServerOK, "hunter2"},
		{"nil password with name change keeps both", func(in *store.ServerInput) { in.Password = nil; in.Name = "X" }, store.ServerOK, "hunter2"},
		// servers.go: a non-nil Password replaces the stored one, so a pointer
		// to "" clears it.
		{"empty password clears it", func(in *store.ServerInput) { in.Password = ptr("") }, store.ServerUntested, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			created, err := st.CreateServer(t.Context(), baseServerInput())
			if err != nil {
				t.Fatalf("CreateServer: %v", err)
			}
			if err := st.SetServerStatus(t.Context(), created.ID, store.ServerOK, baseTime); err != nil {
				t.Fatalf("SetServerStatus: %v", err)
			}

			in := baseServerInput()
			tt.mutate(&in)
			updated, err := st.UpdateServer(t.Context(), created.ID, in)
			if err != nil {
				t.Fatalf("UpdateServer: %v", err)
			}
			if updated.ID != created.ID {
				t.Errorf("ID changed from %s to %s", created.ID, updated.ID)
			}
			if updated.Status != tt.wantStatus {
				t.Errorf("Status = %q, want %q", updated.Status, tt.wantStatus)
			}
			if updated.Password != tt.wantPassword {
				t.Errorf("Password = %q, want %q", updated.Password, tt.wantPassword)
			}
			if updated.Name != in.Name || updated.Host != in.Host || updated.Port != in.Port ||
				updated.TLS != in.TLS || updated.Username != in.Username ||
				updated.Connections != in.Connections || updated.Priority != in.Priority ||
				updated.Enabled != in.Enabled {
				t.Errorf("updated server %+v does not carry input %+v", updated, in)
			}

			stored, err := st.Server(t.Context(), created.ID)
			if err != nil {
				t.Fatalf("Server: %v", err)
			}
			if !sameServer(stored, updated) {
				t.Errorf("Server() = %+v, want what UpdateServer returned: %+v", stored, updated)
			}
		})
	}
}

func TestUpdateServerKeepsLastTestedAtWhenStatusKept(t *testing.T) {
	st := openTestStore(t)
	created, err := st.CreateServer(t.Context(), baseServerInput())
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	if err := st.SetServerStatus(t.Context(), created.ID, store.ServerOK, baseTime); err != nil {
		t.Fatalf("SetServerStatus: %v", err)
	}
	in := baseServerInput()
	in.Name = "Renamed"
	updated, err := st.UpdateServer(t.Context(), created.ID, in)
	if err != nil {
		t.Fatalf("UpdateServer: %v", err)
	}
	if !updated.LastTestedAt.Equal(baseTime) {
		t.Errorf("LastTestedAt = %v, want %v", updated.LastTestedAt, baseTime)
	}
}

// servers.go: "testedAt is stored as LastTestedAt unless it is the zero
// time, which keeps the previous value."
func TestSetServerStatus(t *testing.T) {
	st := openTestStore(t)
	created, err := st.CreateServer(t.Context(), baseServerInput())
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	id := created.ID

	// A time in a non-UTC zone must come back as the same instant in UTC.
	zone := time.FixedZone("CEST", 2*3600)
	first := time.Date(2025, 3, 1, 14, 0, 0, 0, zone)

	steps := []struct {
		name       string
		status     store.ServerStatus
		testedAt   time.Time
		wantStatus store.ServerStatus
		wantTested time.Time
	}{
		{"first test sets status and time", store.ServerOK, first, store.ServerOK, first},
		{"zero time keeps the previous time", store.ServerUnreachable, time.Time{}, store.ServerUnreachable, first},
		{"later test replaces the time", store.ServerLoginFailed, baseTime.Add(time.Hour), store.ServerLoginFailed, baseTime.Add(time.Hour)},
		{"back to untested with zero time", store.ServerUntested, time.Time{}, store.ServerUntested, baseTime.Add(time.Hour)},
	}
	for _, s := range steps {
		if err := st.SetServerStatus(t.Context(), id, s.status, s.testedAt); err != nil {
			t.Fatalf("%s: SetServerStatus: %v", s.name, err)
		}
		got, err := st.Server(t.Context(), id)
		if err != nil {
			t.Fatalf("%s: Server: %v", s.name, err)
		}
		if got.Status != s.wantStatus {
			t.Errorf("%s: Status = %q, want %q", s.name, got.Status, s.wantStatus)
		}
		if !got.LastTestedAt.Equal(s.wantTested) {
			t.Errorf("%s: LastTestedAt = %v, want %v", s.name, got.LastTestedAt, s.wantTested)
		}
		if got.LastTestedAt.Location() != time.UTC {
			t.Errorf("%s: LastTestedAt location = %v, want UTC", s.name, got.LastTestedAt.Location())
		}
	}
}

func TestSetServerStatusZeroTimeOnNeverTestedServer(t *testing.T) {
	st := openTestStore(t)
	created, err := st.CreateServer(t.Context(), baseServerInput())
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	if err := st.SetServerStatus(t.Context(), created.ID, store.ServerUnreachable, time.Time{}); err != nil {
		t.Fatalf("SetServerStatus: %v", err)
	}
	got, err := st.Server(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("Server: %v", err)
	}
	if !got.LastTestedAt.IsZero() {
		t.Errorf("LastTestedAt = %v, want the zero time", got.LastTestedAt)
	}
}
