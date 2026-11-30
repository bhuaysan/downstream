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

// servers.go: "QuotaBytes and QuotaUsedBytes nil ... mean 0 on create."
func TestCreateServerQuota(t *testing.T) {
	tests := []struct {
		name     string
		quota    *int64
		used     *int64
		wantQuot int64
		wantUsed int64
	}{
		{"both nil mean zero", nil, nil, 0, 0},
		{"quota only", ptr(int64(500e9)), nil, 500e9, 0},
		{"used only", nil, ptr(int64(7)), 0, 7},
		{"both set", ptr(int64(500e9)), ptr(int64(38e9)), 500e9, 38e9},
		{"explicit zeros", ptr(int64(0)), ptr(int64(0)), 0, 0},
		// docs/api.md: quotaUsedBytes above quotaBytes is allowed.
		{"used above quota is stored as is", ptr(int64(100)), ptr(int64(150)), 100, 150},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			in := baseServerInput()
			in.QuotaBytes, in.QuotaUsedBytes = tt.quota, tt.used

			got, err := st.CreateServer(t.Context(), in)
			if err != nil {
				t.Fatalf("CreateServer: %v", err)
			}
			if got.QuotaBytes != tt.wantQuot || got.QuotaUsedBytes != tt.wantUsed {
				t.Errorf("created QuotaBytes, QuotaUsedBytes = %d, %d; want %d, %d",
					got.QuotaBytes, got.QuotaUsedBytes, tt.wantQuot, tt.wantUsed)
			}
			stored, err := st.Server(t.Context(), got.ID)
			if err != nil {
				t.Fatalf("Server: %v", err)
			}
			if stored.QuotaBytes != tt.wantQuot || stored.QuotaUsedBytes != tt.wantUsed {
				t.Errorf("Server() QuotaBytes, QuotaUsedBytes = %d, %d; want %d, %d",
					stored.QuotaBytes, stored.QuotaUsedBytes, tt.wantQuot, tt.wantUsed)
			}
			list, err := st.ListServers(t.Context())
			if err != nil {
				t.Fatalf("ListServers: %v", err)
			}
			if len(list) != 1 || list[0].QuotaBytes != tt.wantQuot || list[0].QuotaUsedBytes != tt.wantUsed {
				t.Errorf("ListServers = %+v, want one server with quota %d and used %d", list, tt.wantQuot, tt.wantUsed)
			}
		})
	}
}

// servers.go: "QuotaBytes and QuotaUsedBytes nil keep the stored values on
// update ... A value set on update replaces the stored one."
func TestUpdateServerQuota(t *testing.T) {
	tests := []struct {
		name     string
		quota    *int64
		used     *int64
		wantQuot int64
		wantUsed int64
	}{
		{"both nil keep both", nil, nil, 1000, 250},
		{"quota set keeps used", ptr(int64(2000)), nil, 2000, 250},
		{"used set keeps quota", nil, ptr(int64(10)), 1000, 10},
		{"both set replace both", ptr(int64(5000)), ptr(int64(0)), 5000, 0},
		// An explicit 0 is a value, not "keep": it removes the block but
		// does not touch the used amount.
		{"explicit zero quota removes the block", ptr(int64(0)), nil, 0, 250},
		{"explicit zero used resets the counter", nil, ptr(int64(0)), 1000, 0},
		{"used above quota is allowed", nil, ptr(int64(1500)), 1000, 1500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			in := baseServerInput()
			in.QuotaBytes, in.QuotaUsedBytes = ptr(int64(1000)), ptr(int64(250))
			created, err := st.CreateServer(t.Context(), in)
			if err != nil {
				t.Fatalf("CreateServer: %v", err)
			}

			up := baseServerInput()
			up.QuotaBytes, up.QuotaUsedBytes = tt.quota, tt.used
			updated, err := st.UpdateServer(t.Context(), created.ID, up)
			if err != nil {
				t.Fatalf("UpdateServer: %v", err)
			}
			if updated.QuotaBytes != tt.wantQuot || updated.QuotaUsedBytes != tt.wantUsed {
				t.Errorf("updated QuotaBytes, QuotaUsedBytes = %d, %d; want %d, %d",
					updated.QuotaBytes, updated.QuotaUsedBytes, tt.wantQuot, tt.wantUsed)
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

// servers.go: nil keeps the stored value, including the bytes that
// SaveProgress added since the caller last read the server (docs/api.md: the
// UI sends a PUT without quotaUsedBytes while a download runs).
func TestUpdateServerNilQuotaKeepsBytesAddedByCheckpoints(t *testing.T) {
	st := openTestStore(t)
	in := baseServerInput()
	in.QuotaBytes, in.QuotaUsedBytes = ptr(int64(1000)), ptr(int64(100))
	srv, err := st.CreateServer(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	job := createJob(t, st, "keep.added")
	if err := st.SaveProgress(t.Context(), store.Progress{
		At:      time.Date(2025, 3, 1, 12, 0, 0, 0, time.Local),
		Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 3, Bytes: 50}},
	}); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}

	// srv is stale now (used 100, stored 150). A PUT with nil fields and a
	// changed name must not write the stale 100 back.
	up := baseServerInput()
	up.Name = "Renamed"
	updated, err := st.UpdateServer(t.Context(), srv.ID, up)
	if err != nil {
		t.Fatalf("UpdateServer: %v", err)
	}
	if updated.QuotaBytes != 1000 || updated.QuotaUsedBytes != 150 {
		t.Errorf("after UpdateServer QuotaBytes, QuotaUsedBytes = %d, %d; want 1000, 150",
			updated.QuotaBytes, updated.QuotaUsedBytes)
	}
}

// servers.go: only a change to host, port, TLS, username or password resets
// the status; the quota fields are not part of that list. Status
// "quota-used-up" is saved by the engine and must survive an edit of the
// quota (docs/block-accounts.md "Back in use": the engine, not the store,
// moves the status on).
func TestUpdateServerQuotaChangeKeepsStatus(t *testing.T) {
	tests := []struct {
		name   string
		status store.ServerStatus
	}{
		{"ok", store.ServerOK},
		{"quota used up", store.ServerQuotaUsedUp},
		{"login failed", store.ServerLoginFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			in := baseServerInput()
			in.QuotaBytes, in.QuotaUsedBytes = ptr(int64(1000)), ptr(int64(1000))
			srv, err := st.CreateServer(t.Context(), in)
			if err != nil {
				t.Fatalf("CreateServer: %v", err)
			}
			if err := st.SetServerStatus(t.Context(), srv.ID, tt.status, baseTime); err != nil {
				t.Fatalf("SetServerStatus(%q): %v", tt.status, err)
			}

			up := baseServerInput()
			up.QuotaBytes, up.QuotaUsedBytes = ptr(int64(2000)), ptr(int64(10))
			updated, err := st.UpdateServer(t.Context(), srv.ID, up)
			if err != nil {
				t.Fatalf("UpdateServer: %v", err)
			}
			if updated.Status != tt.status {
				t.Errorf("Status after a quota-only change = %q, want %q", updated.Status, tt.status)
			}
			if !updated.LastTestedAt.Equal(baseTime) {
				t.Errorf("LastTestedAt = %v, want %v (kept)", updated.LastTestedAt, baseTime)
			}
			if updated.QuotaBytes != 2000 || updated.QuotaUsedBytes != 10 {
				t.Errorf("QuotaBytes, QuotaUsedBytes = %d, %d; want 2000, 10", updated.QuotaBytes, updated.QuotaUsedBytes)
			}
		})
	}
}

// servers.go: ServerQuotaUsedUp is the status string "quota-used-up" and
// SetServerStatus stores it like any other status.
func TestSetServerStatusQuotaUsedUp(t *testing.T) {
	if store.ServerQuotaUsedUp != "quota-used-up" {
		t.Errorf("ServerQuotaUsedUp = %q, want %q (docs/api.md)", store.ServerQuotaUsedUp, "quota-used-up")
	}
	st := openTestStore(t)
	srv, err := st.CreateServer(t.Context(), baseServerInput())
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	if err := st.SetServerStatus(t.Context(), srv.ID, store.ServerQuotaUsedUp, baseTime); err != nil {
		t.Fatalf("SetServerStatus: %v", err)
	}
	got, err := st.Server(t.Context(), srv.ID)
	if err != nil {
		t.Fatalf("Server: %v", err)
	}
	if got.Status != store.ServerQuotaUsedUp {
		t.Errorf("Status = %q, want %q", got.Status, store.ServerQuotaUsedUp)
	}
	if !got.LastTestedAt.Equal(baseTime) {
		t.Errorf("LastTestedAt = %v, want %v", got.LastTestedAt, baseTime)
	}
}
