package store_test

import (
	"errors"
	"testing"
	"time"

	"downstream/internal/store"
)

// docs/api.md "Statistics": range is 7d, 30d, 90d, 1y or all and absent
// means 30d; bucket is day, week or month and absent means the range's
// default (day for 7d and 30d, week for 90d, month for 1y and all). The
// values are case-sensitive; anything else is ErrInvalidStatsQuery.
func TestParseStatsQuery(t *testing.T) {
	tests := []struct {
		name       string
		rng, bkt   string
		wantRange  store.StatsRange
		wantBucket store.StatsBucket
	}{
		{"nothing given is 30d by day", "", "", store.StatsRange30d, store.StatsBucketDay},
		{"7d default bucket", "7d", "", store.StatsRange7d, store.StatsBucketDay},
		{"30d default bucket", "30d", "", store.StatsRange30d, store.StatsBucketDay},
		{"90d default bucket", "90d", "", store.StatsRange90d, store.StatsBucketWeek},
		{"1y default bucket", "1y", "", store.StatsRange1y, store.StatsBucketMonth},
		{"all default bucket", "all", "", store.StatsRangeAll, store.StatsBucketMonth},
		{"explicit week on 7d", "7d", "week", store.StatsRange7d, store.StatsBucketWeek},
		{"explicit month on 7d", "7d", "month", store.StatsRange7d, store.StatsBucketMonth},
		{"explicit day on 90d", "90d", "day", store.StatsRange90d, store.StatsBucketDay},
		{"explicit day on 1y", "1y", "day", store.StatsRange1y, store.StatsBucketDay},
		{"explicit week on 1y", "1y", "week", store.StatsRange1y, store.StatsBucketWeek},
		{"explicit day on all", "all", "day", store.StatsRangeAll, store.StatsBucketDay},
		{"bucket alone keeps the 30d default range", "", "week", store.StatsRange30d, store.StatsBucketWeek},
		{"month bucket alone", "", "month", store.StatsRange30d, store.StatsBucketMonth},
	}
	now := time.Date(2025, 3, 12, 12, 0, 0, 0, time.Local)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := store.ParseStatsQuery(tt.rng, tt.bkt, now)
			if err != nil {
				t.Fatalf("ParseStatsQuery(%q, %q): %v", tt.rng, tt.bkt, err)
			}
			if q.Range != tt.wantRange || q.Bucket != tt.wantBucket {
				t.Errorf("ParseStatsQuery(%q, %q) = range %q bucket %q, want %q and %q",
					tt.rng, tt.bkt, q.Range, q.Bucket, tt.wantRange, tt.wantBucket)
			}
			// "now becomes StatsQuery.Now"
			if !q.Now.Equal(now) {
				t.Errorf("Now = %v, want %v", q.Now, now)
			}
		})
	}
}

func TestParseStatsQueryInvalid(t *testing.T) {
	tests := []struct {
		name     string
		rng, bkt string
	}{
		{"unknown range", "14d", ""},
		{"range in days not offered", "365d", ""},
		{"range is case-sensitive", "7D", ""},
		{"ALL is not all", "ALL", ""},
		{"range with a space", " 7d", ""},
		{"range word", "year", ""},
		{"zero days", "0d", ""},
		{"negative days", "-7d", ""},
		{"unknown bucket", "", "hour"},
		{"bucket is case-sensitive", "", "Day"},
		{"plural bucket", "", "weeks"},
		{"bucket with a space", "", "day "},
		{"valid range with a bad bucket", "30d", "year"},
		{"bad range with a valid bucket", "2d", "day"},
		{"both bad", "x", "y"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := store.ParseStatsQuery(tt.rng, tt.bkt, time.Now())
			if !errors.Is(err, store.ErrInvalidStatsQuery) {
				t.Errorf("ParseStatsQuery(%q, %q) error = %v, want ErrInvalidStatsQuery", tt.rng, tt.bkt, err)
			}
		})
	}
}
