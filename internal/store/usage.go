package store

import (
	"context"
	"fmt"
	"time"
)

// UsageTotals is the article bytes one server delivered, from its
// server_usage rows (docs/block-accounts.md).
type UsageTotals struct {
	// TodayBytes is the local day of now, MonthBytes its calendar month.
	TodayBytes int64
	MonthBytes int64
	TotalBytes int64
}

// ServerUsageTotals returns the usage of every server that has
// server_usage rows, by server id. Days and months are those of now in
// the local time zone (time.Local, the daemon's TZ). A server without rows
// is missing from the map, which reads as zeros. Rows of deleted servers,
// which server_usage keeps for statistics, are left out.
func (s *Store) ServerUsageTotals(ctx context.Context, now time.Time) (map[string]UsageTotals, error) {
	today := now.In(time.Local).Format("2006-01-02")
	month := today[:7]
	rows, err := s.db.QueryContext(ctx,
		`SELECT server_id, SUM(bytes),
		        COALESCE(SUM(CASE WHEN day = ? THEN bytes END), 0),
		        COALESCE(SUM(CASE WHEN substr(day, 1, 7) = ? THEN bytes END), 0)
		 FROM server_usage WHERE server_id IN (SELECT id FROM servers) GROUP BY server_id`, today, month)
	if err != nil {
		return nil, fmt.Errorf("server usage totals: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]UsageTotals{}
	for rows.Next() {
		var id string
		var u UsageTotals
		if err := rows.Scan(&id, &u.TotalBytes, &u.TodayBytes, &u.MonthBytes); err != nil {
			return nil, fmt.Errorf("server usage totals: %w", err)
		}
		out[id] = u
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server usage totals: %w", err)
	}
	return out, nil
}
