package store_test

// Stats: range bounds, series buckets, totals and Since
// (docs/api.md "Statistics"). Rows are written directly (job_stats,
// indexer_usage) or through SaveProgress (server_usage); "now" is statsNow,
// Wednesday 2025-03-12.

import (
	"slices"
	"testing"
	"time"

	"downstream/internal/store"
)

// bucketKeys returns the keys of the series.
func bucketKeys(s store.Stats) []string {
	out := make([]string, len(s.Series))
	for i, p := range s.Series {
		out[i] = p.Bucket
	}
	return out
}

// checkBucketSteps fails the test unless the keys are consecutive buckets
// of the given width: days, Mondays one week apart, or first-of-month.
func checkBucketSteps(t *testing.T, bucket store.StatsBucket, keys []string) {
	t.Helper()
	var prev time.Time
	for i, k := range keys {
		d, err := time.ParseInLocation("2006-01-02", k, time.Local)
		if err != nil {
			t.Fatalf("series[%d].Bucket = %q is not YYYY-MM-DD: %v", i, k, err)
		}
		switch bucket {
		case store.StatsBucketWeek:
			// "Weeks start on Monday. A bucket's key is its first day."
			if d.Weekday() != time.Monday {
				t.Errorf("series[%d].Bucket = %q is a %s, want a Monday", i, k, d.Weekday())
			}
		case store.StatsBucketMonth:
			if d.Day() != 1 {
				t.Errorf("series[%d].Bucket = %q is not the first of a month", i, k)
			}
		}
		if i > 0 {
			var want time.Time
			switch bucket {
			case store.StatsBucketDay:
				want = prev.AddDate(0, 0, 1)
			case store.StatsBucketWeek:
				want = prev.AddDate(0, 0, 7)
			case store.StatsBucketMonth:
				want = prev.AddDate(0, 1, 0)
			}
			if localDay(want) != k {
				t.Errorf("series[%d].Bucket = %q, want %q (buckets must be consecutive and oldest first)", i, k, localDay(want))
			}
		}
		prev = d
	}
}

// docs/api.md "Statistics": a range ends today and includes it (7d is today
// and the six days before); the series has one zero-filled entry per bucket
// from the bucket of from to the bucket of to; weeks start on Monday; a
// bucket's key is its first day.
func TestStatsRangeBoundsAndSeriesKeys(t *testing.T) {
	tests := []struct {
		name        string
		rng         store.StatsRange
		bucket      store.StatsBucket
		from        string
		first, last string
		n           int
	}{
		{"7d by day", store.StatsRange7d, store.StatsBucketDay, "2025-03-06", "2025-03-06", "2025-03-12", 7},
		{"30d by day", store.StatsRange30d, store.StatsBucketDay, "2025-02-11", "2025-02-11", "2025-03-12", 30},
		{"90d by day", store.StatsRange90d, store.StatsBucketDay, "2024-12-13", "2024-12-13", "2025-03-12", 90},
		// 1y is 365 days ending today: from is 364 days before today.
		{"1y by day", store.StatsRange1y, store.StatsBucketDay, "2024-03-13", "2024-03-13", "2025-03-12", 365},
		// from 2025-02-11 is a Tuesday: its week starts on Monday 02-10.
		{"30d by week", store.StatsRange30d, store.StatsBucketWeek, "2025-02-11", "2025-02-10", "2025-03-10", 5},
		// from 2025-03-06 is a Thursday, to 03-12 a Wednesday.
		{"7d by week", store.StatsRange7d, store.StatsBucketWeek, "2025-03-06", "2025-03-03", "2025-03-10", 2},
		// from 2024-12-13 is a Friday: week of Monday 2024-12-09.
		{"90d by week", store.StatsRange90d, store.StatsBucketWeek, "2024-12-13", "2024-12-09", "2025-03-10", 14},
		// from 2024-03-13 is a Wednesday: week of Monday 2024-03-11.
		{"1y by week", store.StatsRange1y, store.StatsBucketWeek, "2024-03-13", "2024-03-11", "2025-03-10", 53},
		{"7d by month", store.StatsRange7d, store.StatsBucketMonth, "2025-03-06", "2025-03-01", "2025-03-01", 1},
		{"30d by month", store.StatsRange30d, store.StatsBucketMonth, "2025-02-11", "2025-02-01", "2025-03-01", 2},
		{"90d by month", store.StatsRange90d, store.StatsBucketMonth, "2024-12-13", "2024-12-01", "2025-03-01", 4},
		{"1y by month", store.StatsRange1y, store.StatsBucketMonth, "2024-03-13", "2024-03-01", "2025-03-01", 13},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := openTestStore(t)
			got := statsOf(t, st, tt.rng, tt.bucket)
			if got.Range != tt.rng || got.Bucket != tt.bucket {
				t.Errorf("Range, Bucket = %q, %q; want %q, %q", got.Range, got.Bucket, tt.rng, tt.bucket)
			}
			if got.From != tt.from || got.To != "2025-03-12" {
				t.Errorf("From, To = %q, %q; want %q, 2025-03-12", got.From, got.To, tt.from)
			}
			keys := bucketKeys(got)
			if len(keys) != tt.n || keys[0] != tt.first || keys[len(keys)-1] != tt.last {
				t.Fatalf("series has %d buckets from %q to %q, want %d from %q to %q",
					len(keys), firstOf(keys), lastOf(keys), tt.n, tt.first, tt.last)
			}
			checkBucketSteps(t, tt.bucket, keys)
			for _, p := range got.Series {
				if p.Bytes != 0 || len(p.ByServer) != 0 {
					t.Errorf("empty database: bucket %s = %+v, want zero", p.Bucket, p)
				}
			}
		})
	}
}

func firstOf(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

func lastOf(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[len(s)-1]
}

// StatsQuery.Now: the zero time means time.Now().
func TestStatsZeroNowIsToday(t *testing.T) {
	st := openTestStore(t)
	before := localDay(time.Now())
	got, err := st.Stats(t.Context(), store.StatsQuery{Range: store.StatsRange7d, Bucket: store.StatsBucketDay})
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	after := localDay(time.Now())
	if got.To != before && got.To != after {
		t.Errorf("To = %q, want today (%s)", got.To, before)
	}
}

// Stats doc comment: for range all the series runs from the bucket of Since
// to the bucket of To, and From is "".
func TestStatsRangeAllSeries(t *testing.T) {
	tests := []struct {
		name        string
		bucket      store.StatsBucket
		first, last string
		n           int
	}{
		{"by day", store.StatsBucketDay, "2025-01-15", "2025-03-12", 57},
		// 2025-01-15 is a Wednesday: week of Monday 01-13.
		{"by week", store.StatsBucketWeek, "2025-01-13", "2025-03-10", 9},
		{"by month", store.StatsBucketMonth, "2025-01-01", "2025-03-01", 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			seedJobStats(t, openRaw(t, path), jobStatSeed{Day: "2025-01-15"})
			got := statsOf(t, st, store.StatsRangeAll, tt.bucket)
			if got.From != "" || got.Since != "2025-01-15" || got.To != "2025-03-12" {
				t.Errorf("From, Since, To = %q, %q, %q; want empty, 2025-01-15, 2025-03-12", got.From, got.Since, got.To)
			}
			keys := bucketKeys(got)
			if len(keys) != tt.n || keys[0] != tt.first || keys[len(keys)-1] != tt.last {
				t.Fatalf("series has %d buckets from %q to %q, want %d from %q to %q",
					len(keys), firstOf(keys), lastOf(keys), tt.n, tt.first, tt.last)
			}
			checkBucketSteps(t, tt.bucket, keys)
		})
	}
}

// docs/api.md: "Empty for all while nothing is recorded." Every slice is
// non-nil ("Slices are never nil") and every nullable number is nil.
func TestStatsNothingRecorded(t *testing.T) {
	st := openTestStore(t)
	got := statsOf(t, st, store.StatsRangeAll, store.StatsBucketMonth)
	if got.From != "" || got.Since != "" || got.To != "2025-03-12" {
		t.Errorf("From, Since, To = %q, %q, %q; want empty, empty, 2025-03-12", got.From, got.Since, got.To)
	}
	if got.Series == nil || len(got.Series) != 0 {
		t.Errorf("Series = %#v, want an empty non-nil slice", got.Series)
	}
	if got.Servers == nil || got.Indexers == nil || got.Categories == nil || got.Failures == nil {
		t.Errorf("a slice is nil: servers %v indexers %v categories %v failures %v",
			got.Servers == nil, got.Indexers == nil, got.Categories == nil, got.Failures == nil)
	}
	if got.Totals != (store.StatsTotals{}) {
		t.Errorf("Totals = %+v, want all zero and no rates", got.Totals)
	}
	if got.PostProc != (store.PostProcStats{}) {
		t.Errorf("PostProc = %+v, want zero jobs and nil rates", got.PostProc)
	}

	// A bounded range with no data is still zero-filled.
	got = statsOf(t, st, store.StatsRange7d, store.StatsBucketDay)
	if len(got.Series) != 7 || got.Servers == nil {
		t.Errorf("7d series = %d buckets (servers nil: %v), want 7 and non-nil slices", len(got.Series), got.Servers == nil)
	}
}

// docs/api.md "Statistics" (series, servers): bytes come from server_usage;
// ByServer lists the servers that have bytes in the bucket, in the order of
// Stats.Servers (bytes descending over the range), not in the order of the
// bucket's own bytes.
func TestStatsSeriesStackedByServer(t *testing.T) {
	st := openTestStore(t)
	alpha, beta := namedServer(t, st, "Alpha"), namedServer(t, st, "Beta")
	// Weeks: 2025-02-17 (Thursday 02-20), 2025-03-03 (Monday 03-03 to Sunday
	// 03-09), 2025-03-10.
	bookUsage(t, st, alpha.ID, "2025-02-20", 1, 1000, 0)
	bookUsage(t, st, alpha.ID, "2025-03-03", 1, 100, 0)
	bookUsage(t, st, alpha.ID, "2025-03-05", 1, 50, 0)
	bookUsage(t, st, beta.ID, "2025-03-05", 1, 10, 0)
	bookUsage(t, st, beta.ID, "2025-03-09", 1, 20, 0)
	bookUsage(t, st, alpha.ID, "2025-03-10", 1, 1, 0)
	bookUsage(t, st, beta.ID, "2025-03-12", 1, 5, 0)
	// Before the 30d range, inside 90d.
	bookUsage(t, st, alpha.ID, "2024-12-15", 1, 7, 0)

	t.Run("30d by day", func(t *testing.T) {
		got := statsOf(t, st, store.StatsRange30d, store.StatsBucketDay)
		want := map[string]store.StatsPoint{
			"2025-02-20": {Bytes: 1000, ByServer: []store.ServerBytes{{Server: "Alpha", Bytes: 1000}}},
			"2025-03-03": {Bytes: 100, ByServer: []store.ServerBytes{{Server: "Alpha", Bytes: 100}}},
			// Both servers on one day: order of Stats.Servers (Alpha has more over the range).
			"2025-03-05": {Bytes: 60, ByServer: []store.ServerBytes{{Server: "Alpha", Bytes: 50}, {Server: "Beta", Bytes: 10}}},
			"2025-03-09": {Bytes: 20, ByServer: []store.ServerBytes{{Server: "Beta", Bytes: 20}}},
			"2025-03-10": {Bytes: 1, ByServer: []store.ServerBytes{{Server: "Alpha", Bytes: 1}}},
			"2025-03-12": {Bytes: 5, ByServer: []store.ServerBytes{{Server: "Beta", Bytes: 5}}},
		}
		if len(got.Series) != 30 {
			t.Fatalf("series has %d buckets, want 30", len(got.Series))
		}
		for _, p := range got.Series {
			w := want[p.Bucket]
			if p.Bytes != w.Bytes || !slices.Equal(p.ByServer, w.ByServer) {
				t.Errorf("bucket %s = %+v, want bytes %d by server %v", p.Bucket, p, w.Bytes, w.ByServer)
			}
		}
		if got.Totals.RangeBytes != 1186 || got.Totals.LifetimeBytes != 1193 {
			t.Errorf("RangeBytes, LifetimeBytes = %d, %d; want 1186, 1193 (the 2024 booking is outside 30d)",
				got.Totals.RangeBytes, got.Totals.LifetimeBytes)
		}
	})

	t.Run("30d by week", func(t *testing.T) {
		got := statsOf(t, st, store.StatsRange30d, store.StatsBucketWeek)
		want := map[string]store.StatsPoint{
			"2025-02-17": {Bytes: 1000, ByServer: []store.ServerBytes{{Server: "Alpha", Bytes: 1000}}},
			// Monday to Sunday: 100 + 50 of Alpha, 10 + 20 of Beta.
			"2025-03-03": {Bytes: 180, ByServer: []store.ServerBytes{{Server: "Alpha", Bytes: 150}, {Server: "Beta", Bytes: 30}}},
			// Alpha first although Beta has more in this bucket.
			"2025-03-10": {Bytes: 6, ByServer: []store.ServerBytes{{Server: "Alpha", Bytes: 1}, {Server: "Beta", Bytes: 5}}},
		}
		if want, got := []string{"2025-02-10", "2025-02-17", "2025-02-24", "2025-03-03", "2025-03-10"}, bucketKeys(got); !slices.Equal(got, want) {
			t.Fatalf("keys = %v, want %v", got, want)
		}
		for _, p := range got.Series {
			w := want[p.Bucket]
			if p.Bytes != w.Bytes || !slices.Equal(p.ByServer, w.ByServer) {
				t.Errorf("week %s = %+v, want bytes %d by server %v", p.Bucket, p, w.Bytes, w.ByServer)
			}
		}
	})

	t.Run("90d by month", func(t *testing.T) {
		got := statsOf(t, st, store.StatsRange90d, store.StatsBucketMonth)
		want := map[string]int64{"2024-12-01": 7, "2025-01-01": 0, "2025-02-01": 1000, "2025-03-01": 186}
		if len(got.Series) != len(want) {
			t.Fatalf("series = %v, want %d months", bucketKeys(got), len(want))
		}
		for _, p := range got.Series {
			if p.Bytes != want[p.Bucket] {
				t.Errorf("month %s bytes = %d, want %d", p.Bucket, p.Bytes, want[p.Bucket])
			}
		}
		if got.Totals.RangeBytes != 1193 {
			t.Errorf("RangeBytes = %d, want 1193", got.Totals.RangeBytes)
		}
	})
}

// Stats: Since is the first day with any recorded statistic in job_stats,
// server_usage or indexer_usage, whatever the range.
func TestStatsSince(t *testing.T) {
	type seeds struct {
		job, server, indexer string
	}
	cases := []struct {
		name string
		s    seeds
		want string
	}{
		{"nothing", seeds{}, ""},
		{"job_stats only", seeds{job: "2025-03-02"}, "2025-03-02"},
		{"server_usage only", seeds{server: "2025-03-05"}, "2025-03-05"},
		{"indexer_usage only", seeds{indexer: "2025-03-04"}, "2025-03-04"},
		{"job_stats is the earliest", seeds{job: "2025-02-01", server: "2025-03-05", indexer: "2025-03-04"}, "2025-02-01"},
		{"server_usage is the earliest", seeds{job: "2025-03-02", server: "2024-12-31", indexer: "2025-03-04"}, "2024-12-31"},
		{"indexer_usage is the earliest", seeds{job: "2025-03-02", server: "2025-03-05", indexer: "2025-01-04"}, "2025-01-04"},
	}
	for _, tt := range cases {
		for _, rng := range []store.StatsRange{store.StatsRange7d, store.StatsRangeAll} {
			t.Run(tt.name+"/"+string(rng), func(t *testing.T) {
				st, path := openTestStorePath(t)
				raw := openRaw(t, path)
				if tt.s.job != "" {
					seedJobStats(t, raw, jobStatSeed{Day: tt.s.job})
				}
				if tt.s.server != "" {
					srv := namedServer(t, st, "A")
					bookUsage(t, st, srv.ID, tt.s.server, 1, 1, 0)
				}
				if tt.s.indexer != "" {
					seedIndexerUsage(t, raw, "X", tt.s.indexer, 1, 0, 10, 0)
				}
				got := statsOf(t, st, rng, store.StatsBucketMonth)
				if got.Since != tt.want {
					t.Errorf("Since = %q, want %q (also for a range that starts later)", got.Since, tt.want)
				}
			})
		}
	}
}
