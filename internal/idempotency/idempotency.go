package idempotency

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Register either inserts a new dedup key with hit_count=1 (returning
// first=true) or increments the existing key (returning first=false and the
// new hit_count). It uses INSERT ... ON CONFLICT for atomicity.
func (s *Service) Register(ctx context.Context, deviceNo string, frameSeq uint32) (first bool, hitCount int64, err error) {
	tag, err := s.pool.Exec(ctx,
		`INSERT INTO dedup_keys (device_no, frame_seq) VALUES ($1,$2)
		 ON CONFLICT (device_no, frame_seq) DO NOTHING`,
		deviceNo, int64(frameSeq))
	if err != nil {
		return false, 0, err
	}
	if tag.RowsAffected() == 1 {
		return true, 1, nil
	}
	err = s.pool.QueryRow(ctx,
		`UPDATE dedup_keys SET hit_count=hit_count+1, last_seen_at=now()
		 WHERE device_no=$1 AND frame_seq=$2 RETURNING hit_count`,
		deviceNo, int64(frameSeq)).Scan(&hitCount)
	if err != nil {
		return false, 0, err
	}
	return false, hitCount, nil
}
