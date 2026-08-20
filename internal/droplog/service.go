package droplog

import (
	"context"
	"strconv"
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

type Entry struct {
	DeviceNo *string
	FrameSeq *uint32
	Reason   string
	RawHex   string
}

func (s *Service) Add(ctx context.Context, e Entry) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO frame_drop_logs (device_no, frame_seq, reason, raw_hex) VALUES ($1,$2,$3,$4)`,
		e.DeviceNo, e.FrameSeq, e.Reason, e.RawHex)
	return err
}

type Query struct {
	Reason string
	Limit  int
	Offset int
}

func (s *Service) List(ctx context.Context, q Query) (model.Page[model.FrameDropLog], error) {
	where := ""
	args := make([]any, 0)
	if q.Reason != "" {
		where = " WHERE reason=$1"
		args = append(args, q.Reason)
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM frame_drop_logs`+where, args...).Scan(&total); err != nil {
		return model.Page[model.FrameDropLog]{}, err
	}

	args = append(args, q.Limit, q.Offset)
	idx := len(args) - 1
	order := where + " ORDER BY id DESC LIMIT $" + strconv.Itoa(idx) + " OFFSET $" + strconv.Itoa(idx+1)
	rows, err := s.pool.Query(ctx,
		`SELECT id, device_no, frame_seq, reason, raw_hex, dropped_at FROM frame_drop_logs`+order, args...)
	if err != nil {
		return model.Page[model.FrameDropLog]{}, err
	}
	defer rows.Close()
	items := make([]model.FrameDropLog, 0)
	for rows.Next() {
		var d model.FrameDropLog
		if err := rows.Scan(&d.ID, &d.DeviceNo, &d.FrameSeq, &d.Reason, &d.RawHex, &d.DroppedAt); err != nil {
			return model.Page[model.FrameDropLog]{}, err
		}
		items = append(items, d)
	}
	return model.Page[model.FrameDropLog]{Items: items, Total: total, Limit: q.Limit, Offset: q.Offset}, rows.Err()
}

// ReasonCount is a single bucket of drop reasons over a time window.
type ReasonCount struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

// SummarizeRecent aggregates drop counts grouped by reason since the given
// time. It feeds the periodic drop-summary maintenance job.
func (s *Service) SummarizeRecent(ctx context.Context, since time.Time) ([]ReasonCount, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT reason, count(*) FROM frame_drop_logs WHERE dropped_at >= $1 GROUP BY reason ORDER BY count(*) DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ReasonCount, 0)
	for rows.Next() {
		var rc ReasonCount
		if err := rows.Scan(&rc.Reason, &rc.Count); err != nil {
			return nil, err
		}
		items = append(items, rc)
	}
	return items, rows.Err()
}
