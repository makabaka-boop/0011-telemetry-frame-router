package stats

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/model"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Summary aggregates service-level statistics for the dashboard and stats API.
func (s *Service) Summary(ctx context.Context) (model.StatsSummary, error) {
	var sum model.StatsSummary
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM telemetry_records`).Scan(&sum.TotalReports); err != nil {
		return sum, err
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM frame_drop_logs`).Scan(&sum.TotalDrops); err != nil {
		return sum, err
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM devices WHERE status='registered'`).Scan(&sum.ActiveDevices); err != nil {
		return sum, err
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM device_stats WHERE online_status='online'`).Scan(&sum.OnlineDevices); err != nil {
		return sum, err
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM alerts WHERE status='active'`).Scan(&sum.ActiveAlerts); err != nil {
		return sum, err
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM outbox_events WHERE status='pending'`).Scan(&sum.PendingOutbox); err != nil {
		return sum, err
	}
	if sum.TotalReports > 0 {
		var recent int64
		if err := s.pool.QueryRow(ctx,
			`SELECT count(*) FROM telemetry_records WHERE ingested_at > now() - interval '1 minute'`).Scan(&recent); err != nil {
			return sum, err
		}
		sum.ThroughputPerMin = float64(recent)
	}
	total := sum.TotalReports + sum.TotalDrops
	if total > 0 {
		sum.DropRate = float64(sum.TotalDrops) / float64(total)
	}
	sum.GeneratedAt = time.Now().UTC()
	return sum, nil
}

// Upsert records an aggregate update for a device after a frame is processed.
func (s *Service) Upsert(ctx context.Context, deviceNo string, dropped bool) error {
	var reportInc, dropInc int64
	if dropped {
		dropInc = 1
	} else {
		reportInc = 1
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO device_stats (device_no, report_count, drop_count, last_seen_at, online_status)
		 VALUES ($1,$2,$3,now(),'online')
		 ON CONFLICT (device_no) DO UPDATE SET
		   report_count = device_stats.report_count + EXCLUDED.report_count,
		   drop_count = device_stats.drop_count + EXCLUDED.drop_count,
		   last_seen_at = now(),
		   online_status = 'online',
		   updated_at = now()`,
		deviceNo, reportInc, dropInc)
	return err
}

type DeviceStatsQuery struct {
	Limit  int
	Offset int
}

func (s *Service) ListDevices(ctx context.Context, q DeviceStatsQuery) (model.Page[model.DeviceStat], error) {
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM device_stats`).Scan(&total); err != nil {
		return model.Page[model.DeviceStat]{}, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT device_no, report_count, drop_count, last_seen_at, online_status, updated_at
		 FROM device_stats ORDER BY report_count DESC LIMIT $1 OFFSET $2`, q.Limit, q.Offset)
	if err != nil {
		return model.Page[model.DeviceStat]{}, err
	}
	defer rows.Close()
	items := make([]model.DeviceStat, 0)
	for rows.Next() {
		var d model.DeviceStat
		if err := rows.Scan(&d.DeviceNo, &d.ReportCount, &d.DropCount, &d.LastSeenAt, &d.OnlineStatus, &d.UpdatedAt); err != nil {
			return model.Page[model.DeviceStat]{}, err
		}
		items = append(items, d)
	}
	return model.Page[model.DeviceStat]{Items: items, Total: total, Limit: q.Limit, Offset: q.Offset}, rows.Err()
}

// RecomputeOnline flips devices whose last_seen_at is stale to offline for the
// weekly online-status job.
func (s *Service) RecomputeOnline(ctx context.Context, staleAfter time.Duration) (int64, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE device_stats SET online_status='offline', updated_at=now()
		 WHERE online_status='online' AND last_seen_at < $1`, time.Now().UTC().Add(-staleAfter))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
